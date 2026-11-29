package logger

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"go.uber.org/fx"
)

var Module = fx.Options(
	fx.Provide(New),
)

func New() zerolog.Logger {
	zerolog.CallerMarshalFunc = shortCaller

	output := zerolog.ConsoleWriter{
		Out:        os.Stdout,
		TimeFormat: time.RFC3339,
		// 日志采集端可能原样显示 ANSI 转义码，统一输出无颜色文本。
		NoColor: true,
	}
	return zerolog.New(output).
		With().
		Timestamp().
		Caller().
		Logger()
}

func shortCaller(_ uintptr, file string, line int) string {
	parts := strings.Split(file, "/")
	if len(parts) > 2 {
		file = strings.Join(parts[len(parts)-2:], "/")
	}
	return file + ":" + strconv.Itoa(line)
}
