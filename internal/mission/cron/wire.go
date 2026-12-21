package cron

import "github.com/google/wire"

type Crontab struct {
	ClearArticle          *ClearArticle
	ClearTmpFile          *ClearTmpFile
	ExpireRedEnvelope     *ExpireRedEnvelope
	ExpireMerchantOrder   *ExpireMerchantOrder
	ExpireTalkUserMessage *ExpireTalkUserMessage
	NewsPublishNotify     *NewsPublishNotify
}

var ProviderSet = wire.NewSet(
	wire.Struct(new(ClearArticle), "*"),
	wire.Struct(new(ClearTmpFile), "*"),
	wire.Struct(new(ExpireRedEnvelope), "*"),
	wire.Struct(new(ExpireMerchantOrder), "*"),
	wire.Struct(new(ExpireTalkUserMessage), "*"),
	wire.Struct(new(NewsPublishNotify), "*"),
	wire.Struct(new(Crontab), "*"),
)
