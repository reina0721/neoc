# storage

`pkg/storage` 提供两类存储基础能力：

- 文件工具：本地、内存、只读和 base path 文件系统上的读写、复制、监听、MIME、Excel 工作簿和图片辅助。
- 对象存储：通过项目自有 `StorageClient` 契约接入 local、S3、R2、MinIO 等对象存储。

## 边界

- 业务代码依赖 `Storage`、`StorageClient`、`Config`、`Workbook`、`ImageFormat` 等项目类型。
- `afero`、`excelize`、`imaging`、AWS SDK 等第三方类型只留在实现层或适配子包内部。
- 本包不定义业务文件目录、权限模型、上传 API、鉴权策略或全量清空对象存储入口。
- Console 负责对象存储 Manager 的生命周期，独立使用文件工具的调用方负责释放自己的资源。

## 文件工具示例

```go
fs, err := storage.New(&storage.Config{
    Local: storage.LocalConfig{
        FSType:      storage.FSTypeMemory,
        EnableWatch: false,
    },
})
if err != nil {
    return err
}
defer fs.Close()

if err := fs.WriteFile("hello.txt", []byte("hello"), 0o600); err != nil {
    return err
}
data, err := fs.ReadFile("hello.txt")
```

文件工具由创建它的 consumer 独占生命周期。启用 watch 时，`Close` 会取消并等待内部 goroutine，聚合 Remove 与 watcher Close 错误，并在重复调用时返回第一次 terminal result。`OpenWorkbook`/`CreateWorkbook` 返回的 Workbook 由调用方关闭；`ReadExcelSheet` 会同时保留读取和关闭错误。

## Excel 和图片

```go
book := fs.CreateWorkbook()
if err := book.SetCellValue("Sheet1", "A1", "name"); err != nil {
    return err
}
if err := fs.SaveWorkbook(book, "book.xlsx"); err != nil {
    return err
}

if err := fs.ResizeImage("input.png", "small.png", 200, 0, storage.ImageFormatPNG); err != nil {
    return err
}
```

## 对象存储

```go
manager, err := storage.NewManager(ctx, &storage.Config{
    Driver: storage.DriverLocal,
    Local: storage.LocalConfig{BasePath: "./data"},
})
if err != nil {
    return err
}
defer manager.Close()

client := manager.Primary()
if err := client.Put(ctx, "setup/health.txt", []byte("ok"), storage.PutOptions{ContentType: "text/plain"}); err != nil {
    return err
}
```

`StorageManager.Close` 会同时尝试关闭 local 与 object client，并用 `errors.Join` 保留多个关闭错误。

## Console 装配

Console 的存储适配器返回当代的 `storageapp.Access`。调用方按 `primary`、`local` 或 `object` 路由在回调中借用客户端。

```go
err := access.Use(ctx, storageapp.RoutePrimary, func(client storageapp.Client) error {
    return client.Put(ctx, "documents/report.pdf", content, storage.PutOptions{
        ContentType: "application/pdf",
    })
})
```

默认 Driver 为 local，路径是 `.data/storage`。产品在候选 Manager 通过就绪检查后接纳新请求，旧代排空后关闭自己的 Manager。候选检查失败时，构造方关闭刚创建的 Manager 并返回就绪与清理错误。S3/MinIO 凭据可从环境注入。
