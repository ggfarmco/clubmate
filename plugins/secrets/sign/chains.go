package sign

import "math/big"

const (
	evmDecimals = 18
	unknownCoin = "coin of chain "
)

type chain struct {
	name string
	coin string
}

var chains = map[string]chain{
	"1":        {name: "Ethereum", coin: "ETH"},
	"10":       {name: "OP Mainnet", coin: "ETH"},
	"56":       {name: "BNB Chain", coin: "BNB"},
	"100":      {name: "Gnosis", coin: "xDAI"},
	"137":      {name: "Polygon", coin: "POL"},
	"998":      {name: "HyperEVM testnet", coin: "HYPE"},
	"999":      {name: "HyperEVM", coin: "HYPE"},
	"8453":     {name: "Base", coin: "ETH"},
	"42161":    {name: "Arbitrum One", coin: "ETH"},
	"43114":    {name: "Avalanche", coin: "AVAX"},
	"84532":    {name: "Base Sepolia", coin: "ETH"},
	"421614":   {name: "Arbitrum Sepolia", coin: "ETH"},
	"11155111": {name: "Sepolia", coin: "ETH"},
}

func ChainName(id string) string {
	if c, ok := chains[id]; ok {
		return c.name
	}
	return "Chain " + id
}

func coinOf(id string) string {
	if c, ok := chains[id]; ok {
		return c.coin
	}
	return unknownCoin + id
}

func coins(n *big.Int, id string) string { return units(n, evmDecimals) + " " + coinOf(id) }
