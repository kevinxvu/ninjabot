package strategies

import (
	"github.com/rodrigo-brito/ninjabot/model"
	"github.com/rodrigo-brito/ninjabot/service"
	"github.com/rodrigo-brito/ninjabot/tools/log"
)

// minOrderQuote is the smallest order worth placing, in the quote asset.
const minOrderQuote = 10.0

// tradeLong is the order logic of strategies that are either fully invested or
// fully in cash: it buys with the whole quote balance on enter when there is no
// position, and sells the whole position on exit.
func tradeLong(df *model.Dataframe, broker service.Broker, enter, exit bool) {
	if !enter && !exit {
		return
	}
	asset, quote, err := broker.Position(df.Pair)
	if err != nil {
		log.Error(err)
		return
	}

	inPosition := asset*df.Close.Last(0) >= minOrderQuote
	switch {
	case exit && inPosition:
		_, err = broker.CreateOrderMarket(model.SideTypeSell, df.Pair, asset)
	case enter && !exit && !inPosition && quote >= minOrderQuote:
		_, err = broker.CreateOrderMarketQuote(model.SideTypeBuy, df.Pair, quote)
	}
	if err != nil {
		log.Error(err)
	}
}
