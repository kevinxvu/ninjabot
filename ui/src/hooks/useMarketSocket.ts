import { useEffect, useLayoutEffect, useRef } from 'react';
import type { MarketSocketMessage } from '@/api/types';

interface UseMarketSocketOptions {
  /** Pair/timeframe to stream candles for. Ticker messages are always broadcast. */
  pair?: string;
  timeframe?: string;
  enabled?: boolean;
  onMessage: (message: MarketSocketMessage) => void;
  /** Called when the connection is back after a drop: reload what was missed meanwhile. */
  onReconnect?: () => void;
}

const MIN_RETRY_MS = 1_000;
const MAX_RETRY_MS = 30_000;

function marketSocketUrl() {
  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${protocol}//${window.location.host}/ws/market`;
}

/**
 * Keeps /ws/market open for the lifetime of the component, reconnecting after drops, and
 * subscribes to candle updates.
 */
export function useMarketSocket({
  pair,
  timeframe,
  enabled = true,
  onMessage,
  onReconnect,
}: UseMarketSocketOptions) {
  const handlerRef = useRef(onMessage);
  const reconnectRef = useRef(onReconnect);
  useLayoutEffect(() => {
    handlerRef.current = onMessage;
    reconnectRef.current = onReconnect;
  });

  useEffect(() => {
    if (!enabled) return;

    let ws: WebSocket;
    let retryTimer: number | undefined;
    let retryDelay = MIN_RETRY_MS;
    let opened = false;

    const connect = () => {
      ws = new WebSocket(marketSocketUrl());

      ws.onopen = () => {
        retryDelay = MIN_RETRY_MS;
        if (pair && timeframe) {
          ws.send(JSON.stringify({ action: 'SUBSCRIBE_CANDLE', pair, timeframe }));
        }
        if (opened) reconnectRef.current?.();
        opened = true;
      };

      ws.onmessage = (event) => {
        try {
          handlerRef.current(JSON.parse(event.data) as MarketSocketMessage);
        } catch (error) {
          console.error('Invalid market websocket message', error);
        }
      };

      // Failed connections fire "close" too, so every retry starts here.
      ws.onclose = () => {
        retryTimer = window.setTimeout(connect, retryDelay);
        retryDelay = Math.min(retryDelay * 2, MAX_RETRY_MS);
      };
    };
    connect();

    return () => {
      window.clearTimeout(retryTimer);
      ws.onopen = null;
      ws.onmessage = null;
      ws.onclose = null;
      if (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING) {
        ws.close();
      }
    };
  }, [enabled, pair, timeframe]);
}
