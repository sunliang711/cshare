package handler

import "go.uber.org/fx"

var Module = fx.Options(
	fx.Provide(
		NewHealthHandler,
		NewClientConfigHandler,
		NewPushHandler,
		NewPullHandler,
		NewP2PHandler,
		NewAdminHandler,
	),
)
