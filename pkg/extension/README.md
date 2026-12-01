# extension

产品在编译时用 `NewCatalog` 声明模块标识、必备状态、默认启用状态和依赖。目录会检查缺失依赖、重复声明、依赖环以及不自洽的默认组合。这个包只依赖 Go 标准库。

每次启动或换代，在开启资源之前把本次开关交给 `Catalog.Resolve`。缺省项使用模块的默认值。关闭必备模块、选择未编译模块或关闭仍被依赖的模块会拒绝整个候选。可使用 `errors.As` 提取 `*extension.SelectionError` 判断原因。成功返回的 `Selection` 可安全地在多个调用方之间共享。

```go
catalog, err := extension.NewCatalog([]extension.Module{
	{ID: "catalog", Required: true, DefaultEnabled: true},
	{ID: "export", DependsOn: []extension.ID{"catalog"}},
})
if err != nil {
	return err
}
selected, err := catalog.Resolve(map[extension.ID]bool{"export": true})
if err != nil {
	return err
}
if selected.Enabled("export") {
	// 产品在自己的装配位置构造并安装导出功能。
}
```

产品持有具体构造器和资源，决定每个选中模块贡献哪些入口。Console 将配置文件、定时任务和消息路由映射到这份目录的代码位于 [internal/assembly](../../internal/assembly/catalog.go)。
