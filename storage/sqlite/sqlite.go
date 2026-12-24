package sqlite

import (
	"errors"
	"fmt"
	"time"

	"github.com/samber/lo"
	"gorm.io/gorm"

	"github.com/rodrigo-brito/ninjabot/model"
	"github.com/rodrigo-brito/ninjabot/storage"
)

type SQL struct {
	db *gorm.DB
}

// FromSQL creates a new SQL connection for orders storage. Example of usage:
//
//	import "github.com/glebarez/sqlite"
//	store, err := sqlite.FromSQL(sqlite.Open("sqlite.db"), &gorm.Config{})
//	if err != nil {
//		log.Fatal(err)
//	}
func FromSQL(dialect gorm.Dialector, opts ...gorm.Option) (storage.Storage, error) {
	db, err := gorm.Open(dialect, opts...)
	if err != nil {
		return nil, err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}

	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(100)
	sqlDB.SetConnMaxLifetime(time.Hour)

	err = db.AutoMigrate(&model.Session{}, &model.Order{}, &model.SessionEvent{}, &model.TelegramAlertSettings{})
	if err != nil {
		return nil, err
	}

	return &SQL{
		db: db,
	}, nil
}

// CreateOrder creates a new order in a SQL database
func (s *SQL) CreateOrder(order *model.Order) error {
	result := s.db.Create(order)
	return result.Error
}

// UpdateOrder updates a given order
func (s *SQL) UpdateOrder(order *model.Order) error {
	o := model.Order{ID: order.ID}
	s.db.First(&o)
	o = *order
	result := s.db.Save(&o)
	return result.Error
}

// Orders filters a list of orders given a filter
func (s *SQL) Orders(filters ...storage.OrderFilter) ([]*model.Order, error) {
	orders := make([]*model.Order, 0)

	result := s.db.Find(&orders)
	if result.Error != nil && result.Error != gorm.ErrRecordNotFound {
		return orders, nil
	}

	return lo.Filter(orders, func(order *model.Order, _ int) bool {
		for _, filter := range filters {
			if !filter(*order) {
				return false
			}
		}
		return true
	}), nil
}

// OrdersBySession returns the orders of a session.
func (s *SQL) OrdersBySession(sessionID string) ([]*model.Order, error) {
	var orders []*model.Order
	err := s.db.Where("session_id = ?", sessionID).Find(&orders).Error
	return orders, err
}

// CreateSession creates a new session in the database
func (s *SQL) CreateSession(session *model.Session) error {
	return s.db.Create(session).Error
}

// UpdateSession updates an existing session
func (s *SQL) UpdateSession(session *model.Session) error {
	return s.db.Save(session).Error
}

// SetSessionTelegramAlerts turns the Telegram alerts of a session on or off.
func (s *SQL) SetSessionTelegramAlerts(id string, enabled bool) error {
	return s.setSessionField(id, "telegram_alerts", enabled)
}

// SetSessionLastActive records that the session's bot was running at the given time.
func (s *SQL) SetSessionLastActive(id string, at time.Time) error {
	return s.setSessionField(id, "last_active_at", at)
}

func (s *SQL) setSessionField(id, column string, value any) error {
	result := s.db.Model(&model.Session{}).Where("id = ?", id).UpdateColumn(column, value)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("session %s: %w", id, storage.ErrNotFound)
	}
	return nil
}

// GetSessionsByType returns all sessions of a specific type with their orders.
func (s *SQL) GetSessionsByType(sessionType string) ([]*model.Session, error) {
	var sessions []*model.Session
	err := s.db.Preload("Orders").Where("type = ?", sessionType).Order("created_at desc").Find(&sessions).Error
	return sessions, err
}

// GetSessionByID returns a specific session by its ID, including its orders and events.
func (s *SQL) GetSessionByID(id string) (*model.Session, error) {
	var session model.Session
	err := s.db.Preload("Orders").Preload("Events", func(db *gorm.DB) *gorm.DB {
		return db.Order("created_at asc")
	}).Where("id = ?", id).First(&session).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("session %s: %w", id, storage.ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	return &session, nil
}

func (s *SQL) DeleteSession(id string) error {
	if err := s.db.Where("session_id = ?", id).Delete(&model.SessionEvent{}).Error; err != nil {
		return err
	}
	if err := s.db.Where("session_id = ?", id).Delete(&model.Order{}).Error; err != nil {
		return err
	}
	result := s.db.Where("id = ?", id).Delete(&model.Session{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("session %s: %w", id, storage.ErrNotFound)
	}
	return nil
}

func (s *SQL) CreateSessionEvent(event *model.SessionEvent) error {
	return s.db.Create(event).Error
}

func (s *SQL) GetSessionEvents(sessionID string) ([]model.SessionEvent, error) {
	var events []model.SessionEvent
	err := s.db.Where("session_id = ?", sessionID).Order("created_at asc").Find(&events).Error
	return events, err
}

// GetTelegramAlertSettings returns the saved Telegram settings, or the defaults
// when none were saved yet.
func (s *SQL) GetTelegramAlertSettings() (*model.TelegramAlertSettings, error) {
	var settings model.TelegramAlertSettings
	err := s.db.Where("id = ?", model.TelegramAlertSettingsID).First(&settings).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.DefaultTelegramAlertSettings(), nil
	}
	if err != nil {
		return nil, err
	}
	return &settings, nil
}

// SaveTelegramAlertSettings stores the single Telegram settings row.
func (s *SQL) SaveTelegramAlertSettings(settings *model.TelegramAlertSettings) error {
	settings.ID = model.TelegramAlertSettingsID
	return s.db.Save(settings).Error
}
