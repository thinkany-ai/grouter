package model

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
	"gorm.io/gorm"
)

const (
	RuntimeTypeSandbox = "sandbox"
	RuntimeTypeBrowser = "browser"
)

func IsValidRuntimeType(value string) bool {
	switch value {
	case RuntimeTypeSandbox, RuntimeTypeBrowser:
		return true
	default:
		return false
	}
}

// RuntimeProfile is one concrete stateful runtime on one provider. Unlike a
// ProviderModel it names a template/image/browser plan and snapshots the
// provider cost for the lifetime of a created session.
type RuntimeProfile struct {
	ID                     int            `json:"id" gorm:"primaryKey;autoIncrement"`
	UserID                 int            `json:"user_id" gorm:"not null;default:0;uniqueIndex:idx_runtime_profile_name"`
	Name                   string         `json:"name" gorm:"size:255;not null;uniqueIndex:idx_runtime_profile_name"`
	DisplayName            string         `json:"display_name" gorm:"size:255"`
	RuntimeType            string         `json:"runtime_type" gorm:"size:32;not null;index"`
	ProviderID             int            `json:"provider_id" gorm:"not null;index"`
	Provider               Provider       `json:"provider" gorm:"constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	RuntimeRef             string         `json:"runtime_ref" gorm:"size:512"`
	Capabilities           pq.StringArray `json:"capabilities" gorm:"type:text[]"`
	DefaultParams          string         `json:"default_params" gorm:"type:text"`
	CostMicroUSDPerRequest int64          `json:"cost_micro_usd_per_request" gorm:"not null;default:0"`
	CostMicroUSDPerSecond  int64          `json:"cost_micro_usd_per_second" gorm:"not null;default:0"`
	Status                 int            `json:"status" gorm:"not null;default:1;index"`
	CreatedAt              time.Time      `json:"created_at"`
	UpdatedAt              time.Time      `json:"updated_at"`
}

func (RuntimeProfile) TableName() string { return "runtime_profiles" }

func (p *RuntimeProfile) normalize() {
	p.Name = strings.TrimSpace(p.Name)
	p.DisplayName = strings.TrimSpace(p.DisplayName)
	p.RuntimeType = strings.TrimSpace(p.RuntimeType)
	p.RuntimeRef = strings.TrimSpace(p.RuntimeRef)
	if p.Status == 0 {
		p.Status = 1
	}
}

func (p *RuntimeProfile) BeforeCreate(*gorm.DB) error {
	p.normalize()
	return p.Validate()
}

func (p *RuntimeProfile) BeforeSave(*gorm.DB) error {
	p.Name = strings.TrimSpace(p.Name)
	p.DisplayName = strings.TrimSpace(p.DisplayName)
	p.RuntimeType = strings.TrimSpace(p.RuntimeType)
	p.RuntimeRef = strings.TrimSpace(p.RuntimeRef)
	return p.Validate()
}

func (p *RuntimeProfile) Validate() error {
	if p.Name == "" {
		return fmt.Errorf("runtime profile name is required")
	}
	if !IsValidRuntimeType(p.RuntimeType) {
		return fmt.Errorf("invalid runtime_type %q", p.RuntimeType)
	}
	if p.ProviderID <= 0 {
		return fmt.Errorf("provider_id is required")
	}
	if p.CostMicroUSDPerRequest < 0 || p.CostMicroUSDPerSecond < 0 {
		return fmt.Errorf("runtime cost cannot be negative")
	}
	return nil
}

type RuntimeRoute struct {
	ID                      int                  `json:"id" gorm:"primaryKey;autoIncrement"`
	UserID                  int                  `json:"user_id" gorm:"not null;default:0;uniqueIndex:idx_runtime_route_name"`
	Name                    string               `json:"name" gorm:"size:255;not null;uniqueIndex:idx_runtime_route_name"`
	DisplayName             string               `json:"display_name" gorm:"size:255"`
	RuntimeType             string               `json:"runtime_type" gorm:"size:32;not null;index"`
	PriceMicroUSDPerRequest int64                `json:"price_micro_usd_per_request" gorm:"not null;default:0"`
	PriceMicroUSDPerSecond  int64                `json:"price_micro_usd_per_second" gorm:"not null;default:0"`
	MarkupBPS               int                  `json:"markup_bps" gorm:"not null;default:10000"`
	UseMarkup               bool                 `json:"use_markup" gorm:"not null;default:false"`
	Status                  int                  `json:"status" gorm:"not null;default:1;index"`
	Members                 []RuntimeRouteMember `json:"members" gorm:"constraint:OnDelete:CASCADE;"`
	CreatedAt               time.Time            `json:"created_at"`
	UpdatedAt               time.Time            `json:"updated_at"`
	InheritPrices           bool                 `json:"-" gorm:"-"`
}

func (RuntimeRoute) TableName() string { return "runtime_routes" }

func (r *RuntimeRoute) BeforeCreate(*gorm.DB) error {
	r.normalize()
	return r.Validate()
}

func (r *RuntimeRoute) BeforeSave(*gorm.DB) error {
	r.Name = strings.TrimSpace(r.Name)
	r.DisplayName = strings.TrimSpace(r.DisplayName)
	r.RuntimeType = strings.TrimSpace(r.RuntimeType)
	if r.MarkupBPS <= 0 {
		r.MarkupBPS = DefaultMarkupBPS
	}
	return r.Validate()
}

func (r *RuntimeRoute) normalize() {
	r.Name = strings.TrimSpace(r.Name)
	r.DisplayName = strings.TrimSpace(r.DisplayName)
	r.RuntimeType = strings.TrimSpace(r.RuntimeType)
	if r.MarkupBPS <= 0 {
		r.MarkupBPS = DefaultMarkupBPS
	}
	if r.Status == 0 {
		r.Status = 1
	}
}

func (r *RuntimeRoute) Validate() error {
	if r.Name == "" {
		return fmt.Errorf("runtime route name is required")
	}
	if !IsValidRuntimeType(r.RuntimeType) {
		return fmt.Errorf("invalid runtime_type %q", r.RuntimeType)
	}
	if r.PriceMicroUSDPerRequest < 0 || r.PriceMicroUSDPerSecond < 0 {
		return fmt.Errorf("runtime price cannot be negative")
	}
	return nil
}

type RuntimeRouteMember struct {
	ID               int            `json:"id" gorm:"primaryKey;autoIncrement"`
	RuntimeRouteID   int            `json:"runtime_route_id" gorm:"not null;index;uniqueIndex:idx_runtime_route_member"`
	RuntimeProfileID int            `json:"runtime_profile_id" gorm:"not null;uniqueIndex:idx_runtime_route_member"`
	RuntimeProfile   RuntimeProfile `json:"runtime_profile" gorm:"constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	Priority         int            `json:"priority" gorm:"not null;default:0"`
	Weight           int            `json:"weight" gorm:"not null;default:1"`
	Status           int            `json:"status" gorm:"not null;default:1"`
	CreatedAt        time.Time      `json:"created_at"`
	UpdatedAt        time.Time      `json:"updated_at"`
}

func (RuntimeRouteMember) TableName() string { return "runtime_route_members" }

func (m *RuntimeRouteMember) BeforeCreate(*gorm.DB) error {
	if m.Weight <= 0 {
		m.Weight = 1
	}
	if m.Status == 0 {
		m.Status = 1
	}
	return nil
}

func GetAllRuntimeProfiles() ([]RuntimeProfile, error) {
	var profiles []RuntimeProfile
	err := DB.Preload("Provider").Order("runtime_type ASC, name ASC").Find(&profiles).Error
	return profiles, err
}

func GetRuntimeProfileByID(id int) (*RuntimeProfile, error) {
	var profile RuntimeProfile
	if err := DB.Preload("Provider").First(&profile, id).Error; err != nil {
		return nil, err
	}
	return &profile, nil
}

func SaveRuntimeProfile(profile *RuntimeProfile) error { return DB.Save(profile).Error }
func DeleteRuntimeProfile(id int) error                { return DB.Delete(&RuntimeProfile{}, id).Error }

func GetAllRuntimeRoutes() ([]RuntimeRoute, error) {
	var routes []RuntimeRoute
	err := preloadRuntimeRoute(DB).Order("runtime_type ASC, name ASC").Find(&routes).Error
	return routes, err
}

func GetRuntimeRouteByID(id int) (*RuntimeRoute, error) {
	var route RuntimeRoute
	if err := preloadRuntimeRoute(DB).First(&route, id).Error; err != nil {
		return nil, err
	}
	return &route, nil
}

func preloadRuntimeRoute(db *gorm.DB) *gorm.DB {
	return db.Preload("Members", func(query *gorm.DB) *gorm.DB {
		return query.Order("priority DESC, weight DESC, id ASC")
	}).Preload("Members.RuntimeProfile").Preload("Members.RuntimeProfile.Provider")
}

func SaveRuntimeRoute(route *RuntimeRoute, members []RuntimeRouteMember) error {
	if err := route.Validate(); err != nil {
		return err
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(route).Error; err != nil {
			return err
		}
		if err := tx.Where("runtime_route_id = ?", route.ID).Delete(&RuntimeRouteMember{}).Error; err != nil {
			return err
		}
		for i := range members {
			members[i].ID = 0
			members[i].RuntimeRouteID = route.ID
			if err := tx.Create(&members[i]).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func DeleteRuntimeRoute(id int) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("runtime_route_id = ?", id).Delete(&RuntimeRouteMember{}).Error; err != nil {
			return err
		}
		return tx.Delete(&RuntimeRoute{}, id).Error
	})
}

func ResolveRuntimeRoute(runtimeType, name string) (*RuntimeRoute, error) {
	var route RuntimeRoute
	err := preloadRuntimeRoute(DB).Where("name = ? AND runtime_type = ? AND status = 1 AND user_id = 0", name, runtimeType).First(&route).Error
	if err == nil {
		usable := route.Members[:0]
		for _, member := range route.Members {
			profile := member.RuntimeProfile
			if member.Status == 1 && profile.ID != 0 && profile.Status == 1 && profile.Provider.ID != 0 && profile.Provider.Status == 1 && profile.RuntimeType == runtimeType {
				usable = append(usable, member)
			}
		}
		route.Members = usable
		return &route, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	var profile RuntimeProfile
	if err := DB.Preload("Provider", "status = 1").Where("name = ? AND runtime_type = ? AND status = 1 AND user_id = 0", name, runtimeType).First(&profile).Error; err != nil {
		return nil, err
	}
	if profile.Provider.ID == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &RuntimeRoute{
		Name: name, RuntimeType: runtimeType, MarkupBPS: DefaultMarkupBPS, UseMarkup: true, Status: 1, InheritPrices: true,
		Members: []RuntimeRouteMember{{RuntimeProfileID: profile.ID, RuntimeProfile: profile, Weight: 1, Status: 1}},
	}, nil
}
