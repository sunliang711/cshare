package model

type Response struct {
	Code      int    `json:"code"`
	Msg       string `json:"msg"`
	Data      any    `json:"data"`
	RequestID string `json:"request_id"`
}

type PushResult struct {
	Key        string      `json:"key"`
	TTL        int         `json:"ttl"`
	Size       int         `json:"size"`
	StoredSize int         `json:"stored_size,omitempty"`
	Type       string      `json:"type"`
	Filename   string      `json:"filename,omitempty"`
	FileCount  int         `json:"file_count,omitempty"`
	Files      []ShareFile `json:"files,omitempty"`
	ExpireAt   int64       `json:"expire_at"`
}

type PullTextResult struct {
	Key         string `json:"key"`
	Text        string `json:"text"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	Size        int    `json:"size"`
	Deleted     bool   `json:"deleted"`
}

type PullFilesResult struct {
	Key         string      `json:"key"`
	Filename    string      `json:"filename"`
	ContentType string      `json:"content_type"`
	Size        int         `json:"size"`
	StoredSize  int         `json:"stored_size"`
	FileCount   int         `json:"file_count"`
	Files       []ShareFile `json:"files"`
	Deleted     bool        `json:"deleted"`
}

type DeleteResult struct {
	Key     string `json:"key"`
	Deleted bool   `json:"deleted"`
}

type HealthResult struct {
	Service string `json:"service"`
	Status  string `json:"status"`
	Time    string `json:"time"`
}

type ClientConfigResult struct {
	DefaultTransferMode string `json:"default_transfer_mode"`
}
