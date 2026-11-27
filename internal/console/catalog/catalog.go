// Package catalog 提供不依赖运行资源的 Console HTTP 声明。
package catalog

import "github.com/rin721/go-scaffold-template/internal/transport/http/humabinding"

// HTTPRegistrations 返回选定扩展贡献的离线协议，生成器和应用蓝图共用。
func HTTPRegistrations() []humabinding.Registration {
	return generatedHTTPRegistrations()
}
