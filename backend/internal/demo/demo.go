// Package demo создаёт демо-данные для проверки сервиса: диспетчера, двух курьеров, клиента
// и заказы во всех основных статусах (команда «api demo-seed»).
//
// WhatsApp по демо-заказам при создании не отправляется: такие уведомления сразу помечаются skipped.
// Телефоны получателей — из диапазона +7 700 000 0x xx.
package demo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yerzat45/delivery/backend/internal/auth"
	"github.com/yerzat45/delivery/backend/internal/couriers"
	"github.com/yerzat45/delivery/backend/internal/geocode"
	"github.com/yerzat45/delivery/backend/internal/notify"
	"github.com/yerzat45/delivery/backend/internal/orders"
)

// Учётные записи. Телефоны — из диапазона +7 700 000 0x xx, чтобы не путать с настоящими.
const (
	dispatcherLogin = "demo-dispatcher"
	clientPhone     = "+77000000201"
	clientName      = "Айгерим Нурланова"
)

var demoCouriers = []struct{ name, phone, login string }{
	{"Ерлан Сапаров", "+77000000101", "demo-courier"},
	{"Динара Касымова", "+77000000102", "demo-courier2"},
}

// place — адрес Алматы; координаты — на случай, если геокодер не настроен.
type place struct {
	address  string
	lat, lon float64
}

var (
	office    = place{"проспект Абая, 52", 43.2407, 76.9290}
	esentai   = place{"проспект Аль-Фараби, 77/8", 43.2185, 76.9279}
	dostyk    = place{"проспект Достык, 91", 43.2289, 76.9571}
	tole      = place{"улица Толе би, 59", 43.2545, 76.9344}
	zhibek    = place{"улица Жибек Жолы, 50", 43.2608, 76.9447}
	satpaev   = place{"улица Сатпаева, 90", 43.2364, 76.8836}
	rozybak   = place{"улица Розыбакиева, 247", 43.2032, 76.8922}
	kabanbay  = place{"улица Кабанбай батыра, 83", 43.2481, 76.9421}
	raiymbek  = place{"проспект Райымбека, 212", 43.2712, 76.8961}
	nazarbaev = place{"проспект Назарбаева, 240", 43.2133, 76.9530}
)

// step — смена статуса после создания; courier — номер курьера в demoCouriers.
type step struct {
	status  string
	courier int
	comment string
}

type demoOrder struct {
	byClient  bool
	from, to  place
	recipient string
	phone     string
	comment   string
	steps     []step
}

var demoOrders = []demoOrder{
	{byClient: true, from: office, to: esentai, recipient: "Данияр Ахметов", phone: "+77000000301",
		comment: "Документы в конверте, позвонить за 10 минут"},
	{byClient: true, from: office, to: dostyk, recipient: "Мария Ким", phone: "+77000000302",
		steps: []step{{orders.StatusAssigned, 0, ""}}},
	{from: tole, to: zhibek, recipient: "Асель Тулегенова", phone: "+77000000303", comment: "Хрупкое",
		steps: []step{{orders.StatusAssigned, 0, ""}, {orders.StatusPickedUp, 0, ""}}},
	{from: satpaev, to: rozybak, recipient: "Игорь Павлов", phone: "+77000000304",
		steps: []step{{orders.StatusAssigned, 1, ""}, {orders.StatusPickedUp, 1, ""}, {orders.StatusInTransit, 1, ""}}},
	{byClient: true, from: office, to: kabanbay, recipient: "Нурлан Абенов", phone: "+77000000305",
		steps: []step{{orders.StatusAssigned, 0, ""}, {orders.StatusPickedUp, 0, ""},
			{orders.StatusInTransit, 0, ""}, {orders.StatusDelivered, 0, ""}}},
	{from: raiymbek, to: nazarbaev, recipient: "Сауле Жунусова", phone: "+77000000306"},
	{from: zhibek, to: satpaev, recipient: "Олжас Бекенов", phone: "+77000000307",
		steps: []step{{orders.StatusAssigned, 1, ""}, {orders.StatusPickedUp, 1, ""},
			{orders.StatusFailed, 1, "Получатель не отвечает, дверь не открыли"}}},
}

// Seed создаёт демо-данные в базе pool (миграции уже применены). Возвращает false, если
// демо-клиент уже есть: тогда ничего не меняется. publicURL — для ссылок в уведомлениях,
// geo — для координат адресов (nil — встроенные координаты). recipient — телефон получателя всех
// демо-заказов в виде +7XXXXXXXXXX (пусто — выдуманные номера): на него придут WhatsApp при смене статусов.
func Seed(ctx context.Context, pool *pgxpool.Pool, password, publicURL, recipient string, geo geocode.Geocoder, out io.Writer) (bool, error) {
	if len(password) < 8 {
		return false, errors.New("пароль демо-учётных записей — от 8 символов")
	}
	svc, err := auth.NewService(pool, []byte("demo-seed-only-issues-no-tokens-000000"), time.Hour)
	if err != nil {
		return false, err
	}

	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE login = $1)`, clientPhone).Scan(&exists); err != nil {
		return false, err
	}
	if exists {
		return false, nil
	}

	if _, err := svc.EnsureDispatcher(ctx, dispatcherLogin, password, "Демо-диспетчер"); err != nil {
		return false, fmt.Errorf("dispatcher: %w", err)
	}
	cs := couriers.NewStore(pool)
	courierIDs := make([]int64, len(demoCouriers))
	for i, c := range demoCouriers {
		cr, err := cs.Create(ctx, c.name, c.phone, c.login)
		if err != nil {
			return false, fmt.Errorf("courier %s: %w", c.login, err)
		}
		if err := svc.SetCourierPassword(ctx, cr.ID, password); err != nil {
			return false, fmt.Errorf("courier password %s: %w", c.login, err)
		}
		courierIDs[i] = cr.ID
	}
	client, err := svc.RegisterClient(ctx, clientPhone, password, clientName)
	if err != nil {
		return false, fmt.Errorf("client: %w", err)
	}

	// Уведомления — как в API (web видно на странице отслеживания), но WhatsApp по демо-номерам
	// в той же транзакции помечается skipped, чтобы воркер его не отправил.
	notifier := &notify.Notifier{PublicURL: publicURL}
	store := orders.NewStore(pool)
	store.OnStatus = func(ctx context.Context, tx pgx.Tx, from string, o orders.Order) error {
		if err := notifier.Enqueue(ctx, tx, from, o); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE notifications SET state = 'skipped', last_error = 'демо-данные'
			WHERE order_id = $1 AND channel = 'whatsapp' AND state = 'queued'`, o.ID)
		return err
	}

	locate := func(p place) place {
		if geo == nil {
			return p
		}
		res, err := geo.Geocode(ctx, p.address)
		if err != nil || len(res) == 0 {
			slog.Warn("geocode failed, using built-in coordinates", "address", p.address, "err", err)
			return p
		}
		return place{p.address, res[0].Lat, res[0].Lon}
	}

	for i, d := range demoOrders {
		from, to := locate(d.from), locate(d.to)
		phone := d.phone
		if recipient != "" {
			phone = recipient
		}
		f := orders.Fields{
			SenderName: "ТОО «Демо Логистик»", SenderPhone: "+77000000401",
			PickupAddress: from.address, PickupLat: from.lat, PickupLon: from.lon,
			RecipientName: d.recipient, RecipientPhone: phone,
			DeliveryAddress: to.address, DeliveryLat: to.lat, DeliveryLon: to.lon,
			Comment: d.comment,
		}
		if d.byClient {
			f.SenderName, f.SenderPhone, f.ClientID = clientName, clientPhone, &client.ID
		}
		o, err := store.Create(ctx, f)
		if err != nil {
			return false, fmt.Errorf("order %d: %w", i+1, err)
		}
		for _, s := range d.steps {
			ch := orders.StatusChange{Status: s.status, Comment: s.comment}
			if s.status == orders.StatusAssigned {
				ch.CourierID = &courierIDs[s.courier]
			} else {
				ch.AsCourier = &courierIDs[s.courier]
			}
			if _, err := store.ChangeStatus(ctx, o.ID, ch); err != nil {
				return false, fmt.Errorf("order %d -> %s: %w", i+1, s.status, err)
			}
		}
		fmt.Fprintf(out, "Заказ №%d (%s): %s → %s\n", o.ID, o.TrackingCode, from.address, to.address)
	}

	fmt.Fprintf(out, "\nДемо-учётные записи (пароль у всех один):\n"+
		"  диспетчер: %s\n  курьер:    %s или %s, второй — %s\n  клиент:    %s\n",
		dispatcherLogin, demoCouriers[0].login, demoCouriers[0].phone, demoCouriers[1].login, clientPhone)
	return true, nil
}
