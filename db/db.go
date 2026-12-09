package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/dys2p/digitalgoods"
	"github.com/dys2p/eco/id"
)

type DB struct {
	sqlDB *sql.DB

	// purchases
	insertPurchase               *sql.Stmt
	cleanupPurchases             *sql.Stmt
	getIDByPattern               *sql.Stmt
	getPurchaseByID              *sql.Stmt
	getPurchaseByIDAndAccessKey  *sql.Stmt
	getPurchaseByIDAndPaymentKey *sql.Stmt
	getPurchasesByStatus         *sql.Stmt
	updatePurchase               *sql.Stmt
	updatePurchaseCountry        *sql.Stmt
	updatePurchaseMessage        *sql.Stmt
	updatePurchaseNotify         *sql.Stmt
	updatePurchaseStatus         *sql.Stmt

	// stock
	addToStock      *sql.Stmt
	deleteFromStock *sql.Stmt
	getFromStock    *sql.Stmt // might return less than n rows
	getStock        *sql.Stmt
	getStockAll     *sql.Stmt

	// sales tax log
	getSales   *sql.Stmt
	insertSale *sql.Stmt

	// api users
	deductBalance *sql.Stmt
	getBalance    *sql.Stmt
	getHistorical *sql.Stmt
	getHistory    *sql.Stmt
	insertBalance *sql.Stmt // for testing only
	insertHistory *sql.Stmt
	redactHistory *sql.Stmt
}

func OpenDB(fpath string) (*DB, error) {

	var sqlDB, err = sql.Open("sqlite3", fpath+"?_busy_timeout=10000&_journal=WAL&_sync=NORMAL&cache=shared")
	if err != nil {
		return nil, err
	}

	_, err = sqlDB.Exec(`
		pragma foreign_keys = on;
		create table if not exists purchase (
			id          text not null primary key,
			access_key  text not null,
			payment_key text not null,
			status      text not null,
			message     text not null,
			notifyproto text not null,
			notifyaddr  text not null,
			ordered     text not null, -- json
			delivered   text not null, -- json (codes removed from stock)
			create_date text not null, -- yyyy-mm-dd
			deletedate  text not null, -- yyyy-mm-dd
			countrycode text not null,
			b2bvatid    text not null,
			unique(access_key),
			unique(payment_key)
		);
		create table if not exists stock (
			variant text not null,
			payload text not null primary key,
			addtime int  not null -- yyyy-mm-dd, sell oldest first
		);
		create table if not exists vat_log (
			purchase       text not null, -- six-digit id
			deliverydate   text not null, -- yyyy-mm-dd
			variant        text not null,
			amount         int  not null,
			itemprice      int  not null, -- euro cents
			countrycode    text not null,
			b2bvatid       text not null
		);
		create table if not exists api_balance (
			user    text primary key,
			balance int  not null
		);
		create table if not exists api_history (
			user     text not null,
			date     text not null,
			nonce    text not null,
			stock_id text not null,
			payload  text not null,
			price    int  not null,
			primary key(user, nonce),
			foreign key(user) references api_balance(user)
		);
	`)
	if err != nil {
		return nil, err
	}

	var db = &DB{
		sqlDB: sqlDB,
	}

	mustPrepare := func(s string) *sql.Stmt {
		stmt, err := sqlDB.Prepare(s)
		if err != nil {
			panic(err)
		}
		return stmt
	}

	// purchase
	db.insertPurchase = mustPrepare("insert into purchase (id, access_key, payment_key, status, message, notifyproto, notifyaddr, ordered, delivered, create_date, deletedate, countrycode, b2bvatid) values (?, ?, ?, ?, ?, ?, ?, ?, '[]', ?, ?, ?, ?)")
	db.cleanupPurchases = mustPrepare("delete from purchase where status = ? and deletedate != '' and deletedate < ?")
	db.getIDByPattern = mustPrepare("select id from purchase where id like ? limit 10")
	db.getPurchaseByID = mustPrepare("             select id, access_key, payment_key, status, message, notifyproto, notifyaddr, ordered, delivered, create_date, deletedate, countrycode, b2bvatid from purchase where id = ? limit 1")
	db.getPurchaseByIDAndAccessKey = mustPrepare(" select id, access_key, payment_key, status, message, notifyproto, notifyaddr, ordered, delivered, create_date, deletedate, countrycode, b2bvatid from purchase where id = ? and access_key = ? limit 1")
	db.getPurchaseByIDAndPaymentKey = mustPrepare("select id, access_key, payment_key, status, message, notifyproto, notifyaddr, ordered, delivered, create_date, deletedate, countrycode, b2bvatid from purchase where id = ? and payment_key = ? limit 1")
	db.getPurchasesByStatus = mustPrepare("select id from purchase where status = ?")
	db.updatePurchase = mustPrepare("update purchase set status = ?, delivered = ?, deletedate = ? where id = ?")
	db.updatePurchaseCountry = mustPrepare("update purchase set countrycode = ?                 where id = ?")
	db.updatePurchaseMessage = mustPrepare("update purchase set message = ?, deletedate = ?     where id = ?")
	db.updatePurchaseNotify = mustPrepare(" update purchase set notifyproto = ?, notifyaddr = ? where id = ?")
	db.updatePurchaseStatus = mustPrepare(" update purchase set status = ?, deletedate = ?      where id = ?")

	// stock
	db.addToStock = mustPrepare(`
		insert into stock (variant, payload, addtime)
		values (?, ?, ?)
	`)
	db.deleteFromStock = mustPrepare(`
		delete
		from stock
		where payload = ?
	`) // payload is primary key
	db.getFromStock = mustPrepare(`
		select payload
		from stock
		where variant = ?
		order by addtime asc
		limit ?
	`)
	db.getStock = mustPrepare(`
		select count(1)
		from stock
		where variant = ?
	`)
	db.getStockAll = mustPrepare(`
		select variant, count(1)
		from stock
		group by variant
	`)

	// sales tax log
	db.getSales = mustPrepare(`
		select
			purchase,
			countrycode,
			b2bvatid,
			deliverydate,
			variant,
			amount,
			itemprice
		from vat_log
		where deliverydate >= ?`)
	db.insertSale = mustPrepare("insert into vat_log (purchase, deliverydate, variant, amount, itemprice, countrycode, b2bvatid) values (?, ?, ?, ?, ?, ?, ?)")

	// api
	db.deductBalance = mustPrepare("update api_balance set balance = balance - ? where user = ?")
	db.getBalance = mustPrepare("select balance from api_balance where user = ?")
	db.getHistorical = mustPrepare("select stock_id, payload from api_history where user = ? and nonce = ?")
	db.getHistory = mustPrepare("select date, nonce, stock_id, price from api_history where user = ? order by date asc")
	db.insertBalance = mustPrepare("insert into api_balance (user, balance) values (?, ?)")
	db.insertHistory = mustPrepare("insert into api_history (user, date, nonce, stock_id, payload, price) values (?, ?, ?, ?, ?, ?)")
	db.redactHistory = mustPrepare("update api_history set payload = ? where date < ?") // for all users

	return db, nil
}

func (db *DB) InsertPurchase(purchase *digitalgoods.Purchase) error {
	orderJson, err := json.Marshal(purchase.Ordered)
	if err != nil {
		return err
	}
	for i := 0; i < 5; i++ { // try five times if pay id already exists, see id.New
		purchase.ID = id.New(6, id.AlphanumCaseInsensitiveDigits)
		if _, err = db.insertPurchase.Exec(purchase.ID, purchase.AccessKey, purchase.PaymentKey, purchase.Status, purchase.Message, purchase.NotifyProto, purchase.NotifyAddr, orderJson, purchase.CreateDate, purchase.DeleteDate, purchase.CountryCode, purchase.B2BVATID); err == nil {
			return nil
		}
	}
	log.Printf("database ran out of IDs, or other error: %v", err)
	return errors.New("database ran out of IDs")
}

func (db *DB) AddToStock(variantID, payload string) error {
	_, err := db.addToStock.Exec(variantID, payload, time.Now().Format(digitalgoods.DateFmt))
	return err
}

func (db *DB) GetStock() (digitalgoods.Stock, error) {
	rows, err := db.getStockAll.Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var stock = make(digitalgoods.Stock)
	for rows.Next() {
		var variant string
		var count int
		if err := rows.Scan(&variant, &count); err != nil {
			return nil, err
		}
		stock[variant] = stock[variant] + count
	}
	return stock, nil
}

func (db *DB) Cleanup() error {
	// new
	result, err := db.cleanupPurchases.Exec(digitalgoods.StatusNew, time.Now().Format(digitalgoods.DateFmt))
	if err != nil {
		return err
	}
	if ra, _ := result.RowsAffected(); ra > 0 {
		log.Printf("deleted %d new purchases", ra)
	}

	// finalized
	result, err = db.cleanupPurchases.Exec(digitalgoods.StatusFinalized, time.Now().Format(digitalgoods.DateFmt))
	if err != nil {
		return err
	}
	if ra, _ := result.RowsAffected(); ra > 0 {
		log.Printf("deleted %d finalized purchases", ra)
	}
	return nil
}

func (db *DB) GetIDsByPattern(pattern string) ([]string, error) {
	rows, err := db.getIDByPattern.Query(pattern)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		err := rows.Scan(&id)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// FulfilUnderdelivered calls SetSettled for all underdelivered purchases. It can be called at any time.
func (db *DB) FulfilUnderdelivered(catalog digitalgoods.Catalog) error {
	// no transaction required because SetSettled is idempotent
	rows, err := db.getPurchasesByStatus.Query(digitalgoods.StatusUnderdelivered)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		purchase, err := db.GetPurchaseByID(id)
		if err != nil {
			return err
		}
		if err := db.SetSettled(purchase, catalog); err != nil {
			return err
		}
	}
	return nil
}

func (db *DB) GetPurchaseByID(id string) (*digitalgoods.Purchase, error) {
	return db.getPurchaseWithStmt(db.getPurchaseByID, id)
}

func (db *DB) GetPurchaseByIDAndAccessKey(id, accessKey string) (*digitalgoods.Purchase, error) {
	return db.getPurchaseWithStmt(db.getPurchaseByIDAndAccessKey, id, accessKey)
}

func (db *DB) GetPurchaseByIDAndPaymentKey(id, paymentKey string) (*digitalgoods.Purchase, error) {
	return db.getPurchaseWithStmt(db.getPurchaseByIDAndPaymentKey, id, paymentKey)
}

// can be used within or without a transaction
func (db *DB) getPurchaseWithStmt(stmt *sql.Stmt, args ...any) (*digitalgoods.Purchase, error) {
	var purchase = &digitalgoods.Purchase{}
	var ordered string
	var delivered string
	if err := stmt.QueryRow(args...).Scan(&purchase.ID, &purchase.AccessKey, &purchase.PaymentKey, &purchase.Status, &purchase.Message, &purchase.NotifyProto, &purchase.NotifyAddr, &ordered, &delivered, &purchase.CreateDate, &purchase.DeleteDate, &purchase.CountryCode, &purchase.B2BVATID); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(ordered), &purchase.Ordered); err != nil {
		return nil, fmt.Errorf("unmarshaling ordered: %w", err)
	}
	if err := json.Unmarshal([]byte(delivered), &purchase.Delivered); err != nil {
		return nil, fmt.Errorf("unmarshaling delivered: %w", err)
	}
	return purchase, nil
}

// GetPurchases returns the IDs of all purchases with the given status.
func (db *DB) GetPurchases(status digitalgoods.Status) ([]string, error) {
	rows, err := db.getPurchasesByStatus.Query(status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids = []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (db *DB) SetProcessing(purchase *digitalgoods.Purchase) error {
	_, err := db.updatePurchaseStatus.Exec(digitalgoods.StatusPaymentProcessing, time.Now().AddDate(0, 0, 31).Format(digitalgoods.DateFmt), purchase.ID)
	return err
}

func (db *DB) SetCountry(purchase *digitalgoods.Purchase, countryCode string) error {
	_, err := db.updatePurchaseCountry.Exec(countryCode, purchase.ID)
	return err
}

func (db *DB) SetMessage(purchase *digitalgoods.Purchase, message, deleteDate string) error {
	_, err := db.updatePurchaseMessage.Exec(message, deleteDate, purchase.ID)
	return err
}

func (db *DB) SetNotify(purchase *digitalgoods.Purchase) error {
	_, err := db.updatePurchaseNotify.Exec(purchase.NotifyProto, purchase.NotifyAddr, purchase.ID)
	return err
}

// idempotent, must be called only if the invoice has been paid
func (db *DB) SetSettled(purchase *digitalgoods.Purchase, catalog digitalgoods.Catalog) error {

	tx, err := db.sqlDB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // no effect if tx has been committed

	unfulfilled, err := purchase.GetUnfulfilled()
	if err != nil {
		return err
	}
	if len(unfulfilled) == 0 {
		return nil
	}

	for _, orderRow := range unfulfilled {

		variant, ok := catalog.Variant(orderRow.VariantID)
		if !ok {
			return fmt.Errorf("setting %s settled: variant %s not found", purchase.ID, orderRow.VariantID)
		}

		// get from stock

		rows, err := tx.Stmt(db.getFromStock).Query(variant.StockID(), orderRow.Quantity)
		if err != nil {
			return err
		}
		defer rows.Close()

		var gotQuantity = 0

		for rows.Next() {
			var payload string
			if err := rows.Scan(&payload); err != nil {
				return err
			}
			if _, err := tx.Stmt(db.deleteFromStock).Exec(payload); err != nil {
				return err
			}
			log.Printf("[%s] delivering %s: %s", purchase.ID, variant.StockID(), digitalgoods.Mask(payload))
			purchase.Delivered = append(purchase.Delivered, digitalgoods.DeliveredItem{
				VariantID:    orderRow.VariantID, // not StockID because customer ordered a specific variant
				Payload:      payload,
				DeliveryDate: time.Now().Format(digitalgoods.DateFmt),
			})
			gotQuantity++
		}

		// sales tax log

		if gotQuantity > 0 {
			if _, err := tx.Stmt(db.insertSale).Exec(purchase.ID, time.Now().Format(digitalgoods.DateFmt), orderRow.VariantID, gotQuantity, orderRow.ItemPrice, purchase.CountryCode, purchase.B2BVATID); err != nil {
				return err
			}
		}
	}

	deliveredBytes, err := json.Marshal(purchase.Delivered)
	if err != nil {
		return err
	}

	unfulfilled, err = purchase.GetUnfulfilled()
	if err != nil {
		return err
	}
	if unfulfilled.Empty() {
		purchase.DeleteDate = time.Now().AddDate(0, 0, 31).Format(digitalgoods.DateFmt)
		purchase.Status = digitalgoods.StatusFinalized
	} else {
		purchase.DeleteDate = "" // don't delete
		purchase.Status = digitalgoods.StatusUnderdelivered
	}

	if _, err := tx.Stmt(db.updatePurchase).Exec(purchase.Status, string(deliveredBytes), purchase.DeleteDate, purchase.ID); err != nil {
		return err
	}

	return tx.Commit()
}

func (db *DB) GetSales(minDate string) ([]digitalgoods.Sale, error) {
	rows, err := db.getSales.Query(minDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sales []digitalgoods.Sale
	for rows.Next() {
		var sale digitalgoods.Sale
		if err := rows.Scan(&sale.ID, &sale.Country, &sale.B2BVATID, &sale.PayDate, &sale.VariantID, &sale.Quantity, &sale.ItemPrice); err != nil {
			return nil, err
		}
		sales = append(sales, sale)
	}
	return sales, nil
}

func (db *DB) APIBalance(username string) (int, error) {
	var balance int
	return balance, db.getBalance.QueryRow(username).Scan(&balance)
}

func (db *DB) APIHistory(username string) ([]digitalgoods.HistoryItem, error) {
	rows, err := db.getHistory.Query(username)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var history []digitalgoods.HistoryItem
	for rows.Next() {
		var item digitalgoods.HistoryItem
		if err := rows.Scan(&item.Date, &item.Nonce, &item.Product, &item.Price); err != nil {
			return nil, err
		}
		history = append(history, item)
	}
	return history, nil
}

// for testing only
func (db *DB) APIInsertBalance(username string, balance int) error {
	_, err := db.insertBalance.Exec(username, balance)
	return err
}

// no TOCTOU because SQLite transactions are SERIALIZABLE
func (db *DB) APIPurchase(username, stockID, nonce string, price int) (string, error) {
	tx, err := db.sqlDB.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback() // no effect if tx has been committed

	// check history
	var histPayload string
	var histStockID string
	if err := tx.Stmt(db.getHistorical).QueryRow(username, nonce).Scan(&histStockID, &histPayload); err == nil {
		if histStockID == stockID {
			return histPayload, nil // row with nonce and correct product found
		} else {
			return "", digitalgoods.ErrNonceMismatch // nonce was for different product
		}
	} else if err != sql.ErrNoRows {
		return "", err // other error
	}

	// check balance
	var balance int
	if err := tx.Stmt(db.getBalance).QueryRow(username).Scan(&balance); err != nil {
		return "", err
	}
	if balance < price {
		return "", digitalgoods.ErrLowBalance
	}

	// take from stock
	var payload string
	if err := tx.Stmt(db.getFromStock).QueryRow(stockID, 1).Scan(&payload); err != nil {
		return "", err // stock empty or other error
	}

	// delete from stock
	if _, err := tx.Stmt(db.deleteFromStock).Exec(payload); err != nil {
		return "", err
	}

	// add to history
	date := time.Now().Format(time.DateOnly) // correct date format is important, else it might be redacted too soon or too late
	if _, err := tx.Stmt(db.insertHistory).Exec(username, date, nonce, stockID, payload, price); err != nil {
		return "", err // rollback, don't return payload
	}

	// deduct balance
	if _, err := tx.Stmt(db.deductBalance).Exec(price, username); err != nil {
		return "", err
	}

	log.Printf("[api] delivering %s", stockID)

	if err := tx.Commit(); err != nil {
		return "", err // probably rollback, don't return payload
	}

	return payload, nil
}
