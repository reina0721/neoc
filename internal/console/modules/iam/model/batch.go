package model

// BatchItemSuccess 是批量操作中成功处理的资源引用。
type BatchItemSuccess struct {
	ResourceID string `json:"resourceId"`
}

// BatchItemFailure 是批量操作中单个资源的稳定失败语义。Message 只输出受控
// 文案键，原始错误仍停留在服务端；Retryable 明确告知客户端是否适合逐项重试。
type BatchItemFailure struct {
	ResourceID string `json:"resourceId"`
	Code       string `json:"code"`
	Message    string `json:"message"`
	Retryable  bool   `json:"retryable"`
}
