// Package catalog 保存 Console 产品的模块选择和离线 HTTP 声明。
package catalog

import (
	authhttp "github.com/rin721/go-scaffold-template/internal/module/auth/binding/http/contract"
	iamhttp "github.com/rin721/go-scaffold-template/internal/module/iam/binding/http/contract"
	navigationhttp "github.com/rin721/go-scaffold-template/internal/module/navigation/binding/http"
	organizationhttp "github.com/rin721/go-scaffold-template/internal/module/organization/binding/http"
	"github.com/rin721/go-scaffold-template/internal/transport/http/humabinding"
)

// FeatureID 标识产品可摘除的垂直模块。
type FeatureID string

// Feature 是静态的模块选择及其可公开协议。
type Feature struct {
	ID   FeatureID
	HTTP humabinding.Registration
}

// SelectedFeatures 是产品可摘除模块的唯一选择清单。
func SelectedFeatures() []Feature {
	return []Feature{
		todo(),
	}
}

// HTTPRegistrations 汇集必备模块与本次选择的静态协议。
func HTTPRegistrations(features []Feature) []humabinding.Registration {
	registrations := []humabinding.Registration{
		authhttp.Registration(),
		iamhttp.Registration(),
		organizationhttp.Registration(),
		navigationhttp.Registration(),
	}
	for _, feature := range features {
		if feature.HTTP != nil {
			registrations = append(registrations, feature.HTTP)
		}
	}
	return registrations
}
