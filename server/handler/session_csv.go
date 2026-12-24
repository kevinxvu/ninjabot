package handler

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/rodrigo-brito/ninjabot/model"
	"github.com/rodrigo-brito/ninjabot/tools/log"
)

// handleSessionHistory GET /api/realtime-signals/:id/history: the session's
// orders as CSV, oldest first, with UTC times.
func (h *Handler) handleSessionHistory(w http.ResponseWriter, id string) {
	session, err := h.db.GetSessionByID(id)
	if err != nil {
		writeError(w, errorStatus(err), err.Error())
		return
	}

	buffer := bytes.NewBuffer(nil)
	if err := csv.NewWriter(buffer).WriteAll(sessionHistoryRows(session)); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("write csv: %v", err))
		return
	}

	filename := fmt.Sprintf("signals_%s_%s.csv", session.Pair, shortSessionID(session.ID))
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	if _, err := w.Write(buffer.Bytes()); err != nil {
		log.Errorf("write session csv: %v", err)
	}
}

func sessionHistoryRows(session *model.Session) [][]string {
	number := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

	rows := [][]string{{
		"time", "id", "pair", "side", "type", "status", "reason",
		"price", "quantity", "value", "fee", "profit_pct", "profit_value",
	}}
	for _, order := range session.Orders {
		rows = append(rows, []string{
			signalTimeOf(order, session.Timeframe).UTC().Format(time.RFC3339),
			strconv.FormatInt(order.ID, 10),
			order.Pair,
			string(order.Side),
			string(order.Type),
			string(order.Status),
			string(order.Reason),
			number(order.Price),
			number(order.Quantity),
			number(order.Price * order.Quantity),
			number(order.Fee),
			number(order.Profit * 100),
			number(order.ProfitValue),
		})
	}
	return rows
}
