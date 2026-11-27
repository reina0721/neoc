// Package productpolicy 声明 Console 选择的必备模块。
package productpolicy

// Required 返回 Console 必备模块的有序副本。
func Required() []string {
	return []string{"auth", "iam", "migration", "navigation", "openapi", "ops", "organization", "settings"}
}
