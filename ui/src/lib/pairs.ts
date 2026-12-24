export const QUOTE_ASSETS = ['USDT', 'USDC', 'FDUSD', 'BUSD', 'BTC', 'ETH', 'BNB', 'TRY', 'EUR', 'BRL'];

const DOLLAR_ASSETS = ['USDT', 'USDC', 'FDUSD', 'BUSD', 'TUSD', 'USDP', 'DAI', 'USD1'];
const CRYPTO_QUOTES = ['BTC', 'ETH', 'BNB', 'SOL'];

export function isDollarAsset(asset: string) {
  return DOLLAR_ASSETS.includes(asset);
}

/** Decimals for amounts in a quote asset: 0.0012 BTC must not read as 0.00. */
export function quoteDecimals(quote: string) {
  return CRYPTO_QUOTES.includes(quote) ? 6 : 2;
}

/** Smallest order worth placing in a quote asset; mirrors exchange.MinOrderValue in Go. */
export function minOrderValue(quote: string) {
  if (quote === 'BTC') return 0.0001;
  if (quote === 'ETH') return 0.005;
  return 10;
}

/** Best-effort split of a Binance symbol into base/quote when the API has no info. */
export function splitPair(pair: string) {
  const quote = QUOTE_ASSETS.find((asset) => pair.endsWith(asset) && pair !== asset) ?? 'USDT';
  return {
    asset: pair.endsWith(quote) ? pair.slice(0, -quote.length) : pair,
    quote,
  };
}

/** "BTCUSDT, ETHUSDT," → ["BTCUSDT", "ETHUSDT"] */
export function parsePairList(value: string) {
  return value
    .split(',')
    .map((pair) => pair.trim())
    .filter(Boolean);
}

/** Case-insensitive prefix search with exact matches first. */
export function filterPairs(pairs: string[], search: string) {
  const term = search.trim().toLowerCase();
  if (!term) return pairs;
  return pairs
    .filter((pair) => pair.toLowerCase().startsWith(term))
    .sort((a, b) => {
      if (a.toLowerCase() === term) return -1;
      if (b.toLowerCase() === term) return 1;
      return a.localeCompare(b);
    });
}

export function coinIconUrl(asset: string) {
  return `https://assets.coincap.io/assets/icons/${asset.toLowerCase()}@2x.png`;
}
