// Package httpcontract 保存 Navigation 的 HTTP 数据结构和处理接口。
package httpcontract

import (
	"context"
)

type Menu struct {
	ID               string `json:"id"`
	ModuleID         string `json:"moduleId"`
	RouteID          string `json:"routeId"`
	TitleMessageID   string `json:"titleMessageId"`
	IconID           string `json:"iconId"`
	DefaultParentID  string `json:"defaultParentId"`
	DefaultOrder     int    `json:"defaultOrder"`
	Enabled          bool   `json:"enabled"`
	ParentID         string `json:"parentId"`
	Order            int    `json:"order"`
	Version          uint64 `json:"version"`
	Overridden       bool   `json:"overridden"`
	ParentOverridden bool   `json:"parentOverridden"`
	OrderOverridden  bool   `json:"orderOverridden"`
}

type MenuList struct {
	Items              []Menu `json:"items"`
	CatalogRevision    string `json:"catalogRevision"`
	NavigationRevision string `json:"navigationRevision"`
}
type UpdateMenuRequest struct {
	ID             string  `json:"-"`
	Enabled        bool    `json:"enabled"`
	ParentOverride *string `json:"parentOverride,omitempty"`
	OrderOverride  *int    `json:"orderOverride,omitempty"`
	Version        uint64  `json:"version"`
}
type Revision struct {
	CatalogRevision    string `json:"catalogRevision"`
	NavigationRevision string `json:"navigationRevision"`
}

// Operations 是 HTTP binding 调用业务适配实现的窄接口。
type Operations interface {
	ListMenus(context.Context) (MenuList, error)
	UpdateMenu(context.Context, UpdateMenuRequest) (Revision, error)
}
