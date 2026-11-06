// Package models: tablas del servicio de tiendas. Todas las filas de catálogo llevan
// tenant_id + sync_uuid: la identidad que manda el POS es el sync_uuid (los ids
// numéricos son locales de cada instalación y no sirven de llave).
package models

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"nestorpos_store/src/config"
)

var (
	dbOnce sync.Once
	db     *gorm.DB
)

// DB devuelve la conexión (la abre y migra la primera vez).
func DB() *gorm.DB {
	dbOnce.Do(func() {
		c := config.Get()
		var err error
		db, err = open(c.DBDriver, c.DBDSN)
		if err != nil {
			log.Fatalf("[db] no se pudo abrir la base (%s): %v", c.DBDriver, err)
		}
		if err := autoMigrate(db); err != nil {
			log.Fatalf("[db] migración: %v", err)
		}
	})
	return db
}

func open(driver, dsn string) (*gorm.DB, error) {
	gcfg := &gorm.Config{
		// "record not found" de un First() es flujo normal (¿ya existe esta imagen?), no
		// un error; sin esto el log se llena de falsos positivos. Sin colores: el log de
		// producción va a archivo.
		Logger: logger.New(log.New(os.Stdout, "", log.LstdFlags), logger.Config{
			SlowThreshold: 800 * time.Millisecond, LogLevel: logger.Warn, IgnoreRecordNotFoundError: true, Colorful: false,
		}),
		DisableForeignKeyConstraintWhenMigrating: true,
		NowFunc:                                  func() time.Time { return time.Now().UTC() },
	}
	switch driver {
	case "mysql":
		g, err := gorm.Open(mysql.Open(dsn), gcfg)
		if err != nil {
			return nil, err
		}
		sqlDB, _ := g.DB()
		sqlDB.SetMaxOpenConns(40)
		sqlDB.SetMaxIdleConns(10)
		sqlDB.SetConnMaxLifetime(30 * time.Minute)
		return g, nil
	case "sqlite", "":
		// SQLite crea el archivo pero no la carpeta.
		if path := strings.TrimPrefix(strings.SplitN(dsn, "?", 2)[0], "file:"); path != "" && path != ":memory:" {
			_ = os.MkdirAll(filepath.Dir(path), 0o755)
		}
		g, err := gorm.Open(sqlite.Open(dsn), gcfg)
		if err != nil {
			return nil, err
		}
		sqlDB, _ := g.DB()
		// SQLite serializa escrituras; con WAL los lectores no se bloquean. Pocas
		// conexiones evitan que el worker de ingesta y la tienda se peleen el candado.
		sqlDB.SetMaxOpenConns(4)
		return g, nil
	default:
		return nil, fmt.Errorf("driver desconocido %q (usa sqlite o mysql)", driver)
	}
}

func autoMigrate(g *gorm.DB) error {
	// Antes había UNA foto por producto (índice único); con la galería son varias.
	if m := g.Migrator(); m.HasIndex(&ProductImage{}, "ux_img_prod") {
		if err := m.DropIndex(&ProductImage{}, "ux_img_prod"); err != nil {
			return err
		}
	}
	// Columnas que se agregaron después: en una base que ya existía pueden haber
	// quedado NULL (en SQL «reserved + 1» con NULL da NULL), y SQLite no deja
	// volverlas NOT NULL con NULLs adentro. Se rellenan ANTES de migrar.
	m := g.Migrator()
	for _, c := range []struct {
		model            any
		table, col, zero string
	}{
		{&Product{}, "products", "reserved", "0"},
		{&Offer{}, "offers", "discount_type", "0"},
		{&Offer{}, "offers", "discount_value", "0"},
		{&Order{}, "orders", "stock_state", "''"},
		{&Product{}, "products", "rating_count", "0"},
		{&Tenant{}, "tenants", "search_app_id", "''"},
		{&Tenant{}, "tenants", "search_index", "''"},
		{&Tenant{}, "tenants", "search_records", "0"},
		{&Tenant{}, "tenants", "search_error", "''"},
		{&Product{}, "products", "rating_sum", "0"},
	} {
		if m.HasColumn(c.model, c.col) {
			if err := g.Exec("UPDATE " + c.table + " SET " + c.col + " = " + c.zero + " WHERE " + c.col + " IS NULL").Error; err != nil {
				return err
			}
		}
	}
	if err := g.AutoMigrate(
		&Tenant{}, &TenantSecret{},
		&Department{}, &Family{}, &Subfamily{}, &PosClass{},
		&Product{}, &ProductImage{}, &StockLocation{},
		&Offer{}, &OfferProductDiscount{},
		&InboxMessage{},
		&Order{}, &OrderItem{}, &OrderEvent{},
		&EditorSession{}, &EditorLock{}, &ConfigVersion{}, &Asset{},
		&AdminUser{}, &AdminSession{},
		&Review{}, &SearchUsage{}, &Notification{},
		&Customer{}, &CustomerAddress{}, &CustomerSession{}, &CustomerCode{},
	); err != nil {
		return err
	}
	return nil
}

// IsUniqueViolation reconoce el choque de índice único en los dos motores. Se usa
// para la idempotencia del inbox: el índice es el árbitro, no un SELECT previo.
func IsUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "unique constraint") || strings.Contains(s, "duplicate entry") || strings.Contains(s, "constraint failed: unique")
}
