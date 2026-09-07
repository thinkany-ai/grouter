package model

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	ServiceTypeMCP     = "mcp"
	ServiceTypeWeb     = "web"
	ServiceTypeSandbox = "sandbox"
	ServiceTypeBrowser = "browser"
)

const (
	ServiceAdapterMCP         = "mcp"
	ServiceAdapterTavily      = "tavily"
	ServiceAdapterExa         = "exa"
	ServiceAdapterSearXNG     = "searxng"
	ServiceAdapterE2B         = "e2b"
	ServiceAdapterCloudflare  = "cloudflare"
	ServiceAdapterBoxLite     = "boxlite"
	ServiceAdapterBrowserbase = "browserbase"
)

func IsValidServiceType(value string) bool {
	switch value {
	case ServiceTypeMCP, ServiceTypeWeb, ServiceTypeSandbox, ServiceTypeBrowser:
		return true
	default:
		return false
	}
}

func ServiceAdapterType(adapter string) string {
	switch adapter {
	case ServiceAdapterMCP:
		return ServiceTypeMCP
	case ServiceAdapterTavily, ServiceAdapterExa, ServiceAdapterSearXNG:
		return ServiceTypeWeb
	case ServiceAdapterE2B, ServiceAdapterCloudflare, ServiceAdapterBoxLite:
		return ServiceTypeSandbox
	case ServiceAdapterBrowserbase:
		return ServiceTypeBrowser
	default:
		return ""
	}
}

func DefaultServiceBaseURL(adapter string) string {
	switch adapter {
	case ServiceAdapterTavily:
		return "https://api.tavily.com"
	case ServiceAdapterExa:
		return "https://api.exa.ai"
	case ServiceAdapterE2B:
		return "https://api.e2b.app"
	case ServiceAdapterBrowserbase:
		return "https://api.browserbase.com"
	default:
		return ""
	}
}

// Service is one directly configured remote capability endpoint. Unlike a
// model it has no provider parent and no upstream-model child: routing points
// straight to service rows.
type Service struct {
	ID          int    `json:"id" gorm:"primaryKey;autoIncrement"`
	UserID      int    `json:"user_id" gorm:"not null;default:0;uniqueIndex:idx_service_name"`
	Name        string `json:"name" gorm:"size:255;not null;uniqueIndex:idx_service_name"`
	ServiceType string `json:"service_type" gorm:"size:32;not null;index"`
	Adapter     string `json:"adapter" gorm:"size:32;not null;index"`
	BaseURL     string `json:"base_url" gorm:"size:1024;not null"`
	Key         string `json:"-" gorm:"size:2048"`
	Status      int    `json:"status" gorm:"not null;default:1;index"`

	// Legacy IDs make the one-time provider/model migration resumable. They are
	// intentionally not part of the public service API.
	LegacyProviderID      int `json:"-" gorm:"index"`
	LegacyProviderModelID int `json:"-" gorm:"index"`

	// Reference and DefaultParams preserve optional runtime template/project
	// configuration imported from the earlier provider-model representation.
	// New basic service configurations normally leave both empty.
	Reference     string `json:"-" gorm:"size:512"`
	DefaultParams string `json:"-" gorm:"type:text"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	plainKey string `gorm:"-" json:"-"`
}

func (Service) TableName() string { return "services" }

func (s *Service) normalize() {
	s.Name = strings.TrimSpace(s.Name)
	s.ServiceType = strings.TrimSpace(s.ServiceType)
	s.Adapter = strings.TrimSpace(s.Adapter)
	s.BaseURL = strings.TrimRight(strings.TrimSpace(s.BaseURL), "/")
	s.Reference = strings.TrimSpace(s.Reference)
}

func (s *Service) Validate() error {
	if s.Name == "" {
		return fmt.Errorf("service name is required")
	}
	if !IsValidServiceType(s.ServiceType) {
		return fmt.Errorf("invalid service_type %q", s.ServiceType)
	}
	if ServiceAdapterType(s.Adapter) != s.ServiceType {
		return fmt.Errorf("adapter %q does not support service type %q", s.Adapter, s.ServiceType)
	}
	if s.BaseURL == "" {
		return fmt.Errorf("service base_url is required")
	}
	parsed, err := url.Parse(s.BaseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("service base_url must be an absolute http or https URL")
	}
	return nil
}

func (s *Service) BeforeCreate(*gorm.DB) error {
	s.normalize()
	return s.Validate()
}

func (s *Service) BeforeSave(*gorm.DB) error {
	s.normalize()
	if err := s.Validate(); err != nil {
		return err
	}
	s.plainKey = s.Key
	stored, err := encryptSecret(s.Key)
	if err != nil {
		return err
	}
	s.Key = stored
	return nil
}

func (s *Service) AfterSave(*gorm.DB) error {
	if s.plainKey != "" {
		s.Key = s.plainKey
		s.plainKey = ""
	}
	return nil
}

func (s *Service) AfterFind(*gorm.DB) error {
	plain, err := decryptSecret(s.Key)
	if err != nil {
		return fmt.Errorf("service %d (%s): %w", s.ID, s.Name, err)
	}
	s.Key = plain
	return nil
}

type SafeService struct {
	ID          int       `json:"id"`
	UserID      int       `json:"user_id"`
	Name        string    `json:"name"`
	ServiceType string    `json:"service_type"`
	Adapter     string    `json:"adapter"`
	BaseURL     string    `json:"base_url"`
	Status      int       `json:"status"`
	HasKey      bool      `json:"has_key"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (s *Service) Safe() SafeService {
	return SafeService{
		ID: s.ID, UserID: s.UserID, Name: s.Name, ServiceType: s.ServiceType,
		Adapter: s.Adapter, BaseURL: s.BaseURL, Status: s.Status, HasKey: s.Key != "",
		CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
}

func GetAllServices() ([]Service, error) {
	var services []Service
	err := DB.Order("service_type ASC, name ASC").Find(&services).Error
	return services, err
}

func GetServiceByID(id int) (*Service, error) {
	var service Service
	if err := DB.First(&service, id).Error; err != nil {
		return nil, err
	}
	return &service, nil
}

func SaveService(service *Service) error {
	disabled := service.Status == 0
	if err := DB.Save(service).Error; err != nil {
		return err
	}
	if disabled {
		return DB.Exec("UPDATE services SET status = 0 WHERE id = ?", service.ID).Error
	}
	return nil
}

func DeleteService(id int) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var active int64
		if tx.Migrator().HasColumn(&SandboxSession{}, "service_id") {
			if err := tx.Model(&SandboxSession{}).Where("service_id = ? AND status = ?", id, SandboxSessionActive).Count(&active).Error; err != nil {
				return err
			}
		}
		if tx.Migrator().HasColumn(&BrowserSession{}, "service_id") {
			var browserActive int64
			if err := tx.Model(&BrowserSession{}).Where("service_id = ? AND status = ?", id, BrowserSessionActive).Count(&browserActive).Error; err != nil {
				return err
			}
			active += browserActive
		}
		if active > 0 {
			return fmt.Errorf("service has active sandbox or browser sessions")
		}
		return tx.Delete(&Service{}, id).Error
	})
}

type ServiceRoute struct {
	ID                 int                  `json:"id" gorm:"primaryKey;autoIncrement"`
	UserID             int                  `json:"user_id" gorm:"not null;default:0;uniqueIndex:idx_service_route_name"`
	Name               string               `json:"name" gorm:"size:255;not null;uniqueIndex:idx_service_route_name"`
	ServiceType        string               `json:"service_type" gorm:"size:32;not null;index"`
	Status             int                  `json:"status" gorm:"not null;default:1;index"`
	LegacyModelRouteID int                  `json:"-" gorm:"index"`
	Members            []ServiceRouteMember `json:"members" gorm:"constraint:OnDelete:CASCADE;"`
	CreatedAt          time.Time            `json:"created_at"`
	UpdatedAt          time.Time            `json:"updated_at"`
}

func (ServiceRoute) TableName() string { return "service_routes" }

func (r *ServiceRoute) normalize() {
	r.Name = strings.TrimSpace(r.Name)
	r.ServiceType = strings.TrimSpace(r.ServiceType)
}

func (r *ServiceRoute) Validate() error {
	if r.Name == "" {
		return fmt.Errorf("service route name is required")
	}
	if !IsValidServiceType(r.ServiceType) {
		return fmt.Errorf("invalid service_type %q", r.ServiceType)
	}
	return nil
}

func (r *ServiceRoute) BeforeCreate(*gorm.DB) error {
	r.normalize()
	return r.Validate()
}

func (r *ServiceRoute) BeforeSave(*gorm.DB) error {
	r.normalize()
	return r.Validate()
}

type ServiceRouteMember struct {
	ID             int       `json:"id" gorm:"primaryKey;autoIncrement"`
	ServiceRouteID int       `json:"service_route_id" gorm:"not null;index;uniqueIndex:idx_service_route_member"`
	ServiceID      int       `json:"service_id" gorm:"not null;uniqueIndex:idx_service_route_member"`
	Service        Service   `json:"service" gorm:"constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	Priority       int       `json:"priority" gorm:"not null;default:0"`
	Weight         int       `json:"weight" gorm:"not null;default:1"`
	Status         int       `json:"status" gorm:"not null;default:1"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (ServiceRouteMember) TableName() string { return "service_route_members" }

func (m *ServiceRouteMember) BeforeCreate(*gorm.DB) error {
	if m.Weight <= 0 {
		m.Weight = 1
	}
	return nil
}

func preloadServiceRoute(db *gorm.DB) *gorm.DB {
	return db.Preload("Members", func(query *gorm.DB) *gorm.DB {
		return query.Order("priority DESC, weight DESC, id ASC")
	}).Preload("Members.Service")
}

func GetAllServiceRoutes() ([]ServiceRoute, error) {
	var routes []ServiceRoute
	err := preloadServiceRoute(DB).Order("service_type ASC, name ASC").Find(&routes).Error
	return routes, err
}

func GetServiceRouteByID(id int) (*ServiceRoute, error) {
	var route ServiceRoute
	if err := preloadServiceRoute(DB).First(&route, id).Error; err != nil {
		return nil, err
	}
	return &route, nil
}

func SaveServiceRoute(route *ServiceRoute, members []ServiceRouteMember) error {
	if err := route.Validate(); err != nil {
		return err
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		for _, member := range members {
			var service Service
			if err := tx.Select("id", "service_type").First(&service, member.ServiceID).Error; err != nil {
				return fmt.Errorf("load route service %d: %w", member.ServiceID, err)
			}
			if service.ServiceType != route.ServiceType {
				return fmt.Errorf("service %d has type %s, route requires %s", service.ID, service.ServiceType, route.ServiceType)
			}
		}
		disabled := route.Status == 0
		if err := tx.Save(route).Error; err != nil {
			return err
		}
		if disabled {
			if err := tx.Exec("UPDATE service_routes SET status = 0 WHERE id = ?", route.ID).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("service_route_id = ?", route.ID).Delete(&ServiceRouteMember{}).Error; err != nil {
			return err
		}
		for index := range members {
			memberDisabled := members[index].Status == 0
			members[index].ID = 0
			members[index].ServiceRouteID = route.ID
			if err := tx.Create(&members[index]).Error; err != nil {
				return err
			}
			if memberDisabled {
				if err := tx.Exec("UPDATE service_route_members SET status = 0 WHERE id = ?", members[index].ID).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func DeleteServiceRoute(id int) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("service_route_id = ?", id).Delete(&ServiceRouteMember{}).Error; err != nil {
			return err
		}
		return tx.Delete(&ServiceRoute{}, id).Error
	})
}

// ResolveServiceRoute returns a configured route, or a synthetic one-member
// route when the caller uses a service's name directly.
func ResolveServiceRoute(serviceType, name string) (*ServiceRoute, error) {
	var route ServiceRoute
	err := preloadServiceRoute(DB).
		Where("name = ? AND service_type = ? AND status = 1 AND user_id = 0", strings.TrimSpace(name), serviceType).
		First(&route).Error
	if err == nil {
		usable := route.Members[:0]
		for _, member := range route.Members {
			if member.Status == 1 && member.Service.ID != 0 && member.Service.Status == 1 && member.Service.ServiceType == serviceType {
				usable = append(usable, member)
			}
		}
		route.Members = usable
		return &route, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	var service Service
	if err := DB.Where("name = ? AND service_type = ? AND status = 1 AND user_id = 0", strings.TrimSpace(name), serviceType).First(&service).Error; err != nil {
		return nil, err
	}
	return &ServiceRoute{
		Name: service.Name, ServiceType: service.ServiceType, Status: 1,
		Members: []ServiceRouteMember{{ServiceID: service.ID, Service: service, Weight: 1, Status: 1}},
	}, nil
}
