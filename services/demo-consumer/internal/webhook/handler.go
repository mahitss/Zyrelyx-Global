package webhook

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"suturehook/demo-consumer/internal/health"
	"suturehook/demo-consumer/internal/httpx"
)

const maxBodyBytes = 1 << 20

type fieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

type errorBody struct {
	Error  string       `json:"error"`
	Fields []fieldError `json:"fields"`
}

type acceptBody struct {
	Status       string `json:"status"`
	OrderID      string `json:"order_id"`
	Deduplicated bool   `json:"deduplicated"`
}

type order struct {
	OrderID       string
	CustomerEmail string
	AmountCents   int64
	Currency      string
}

// NewRouter serves health and the order webhook contract.
func NewRouter(store *Store) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health.Live)
	mux.HandleFunc("HEAD /healthz", health.Live)
	mux.HandleFunc("POST /webhooks/orders", receive(store))
	return secure(mux)
}

func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func receive(store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !jsonContentType(r.Header.Get("Content-Type")) {
			writeError(w, http.StatusUnsupportedMediaType, "invalid_content_type", nil)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		defer r.Body.Close()
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", nil)
				return
			}
			writeError(w, http.StatusBadRequest, "invalid_body", nil)
			return
		}

		parsed, fields, ok := validate(raw)
		if !ok {
			writeError(w, http.StatusUnprocessableEntity, "validation_failed", fields)
			return
		}

		idem := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		if len(idem) > 200 {
			writeError(w, http.StatusUnprocessableEntity, "validation_failed", []fieldError{{
				Field:   "Idempotency-Key",
				Message: "must be at most 200 characters",
			}})
			return
		}

		orderID, dedup := store.Reserve(idem, parsed.OrderID)
		httpx.JSON(w, http.StatusOK, acceptBody{
			Status:       "accepted",
			OrderID:      orderID,
			Deduplicated: dedup,
		})
	}
}

func writeError(w http.ResponseWriter, status int, code string, fields []fieldError) {
	if fields == nil {
		fields = []fieldError{}
	}
	httpx.JSON(w, status, errorBody{Error: code, Fields: fields})
}

func jsonContentType(header string) bool {
	media, params, err := mime.ParseMediaType(header)
	if err != nil || !strings.EqualFold(media, "application/json") {
		return false
	}
	charset, ok := params["charset"]
	if !ok {
		return true
	}
	charset = strings.ToLower(strings.TrimSpace(charset))
	return charset == "utf-8" || charset == "utf8"
}

func validate(raw []byte) (order, []fieldError, bool) {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	var payload map[string]json.RawMessage
	if err := dec.Decode(&payload); err != nil {
		return order{}, []fieldError{{Field: "body", Message: "must be a JSON object"}}, false
	}
	if dec.More() {
		return order{}, []fieldError{{Field: "body", Message: "must be a single JSON object"}}, false
	}

	var fields []fieldError
	known := map[string]struct{}{
		"order_id":       {},
		"customer_email": {},
		"amount_cents":   {},
		"currency":       {},
	}

	parsed := order{}
	if value, message, ok := requiredString(payload, "order_id"); ok {
		if message = orderIDMessage(value); message != "" {
			fields = append(fields, fieldError{Field: "order_id", Message: message})
		} else {
			parsed.OrderID = value
		}
	} else {
		fields = append(fields, fieldError{Field: "order_id", Message: message})
	}

	if value, message, ok := requiredString(payload, "customer_email"); ok {
		if !validEmail(value) {
			fields = append(fields, fieldError{Field: "customer_email", Message: "must be an email address"})
		} else {
			parsed.CustomerEmail = value
		}
	} else {
		fields = append(fields, fieldError{Field: "customer_email", Message: message})
	}

	if value, message, ok := requiredAmount(payload); ok {
		parsed.AmountCents = value
	} else {
		fields = append(fields, fieldError{Field: "amount_cents", Message: message})
	}

	if value, message, ok := requiredString(payload, "currency"); ok {
		if !validCurrency(value) {
			fields = append(fields, fieldError{Field: "currency", Message: "must be a 3-letter uppercase currency code"})
		} else {
			parsed.Currency = value
		}
	} else {
		fields = append(fields, fieldError{Field: "currency", Message: message})
	}

	var unknown []string
	for key := range payload {
		if _, ok := known[key]; !ok {
			unknown = append(unknown, key)
		}
	}
	sort.Strings(unknown)
	for _, key := range unknown {
		fields = append(fields, fieldError{Field: key, Message: "is not allowed"})
	}

	if len(fields) > 0 {
		return order{}, fields, false
	}
	return parsed, nil, true
}

func requiredString(payload map[string]json.RawMessage, field string) (string, string, bool) {
	raw, ok := payload[field]
	if !ok || string(raw) == "null" {
		return "", "required", false
	}
	if len(raw) == 0 || raw[0] != '"' {
		return "", "must be a string", false
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", "must be a string", false
	}
	return value, "", true
}

func orderIDMessage(value string) string {
	if strings.TrimSpace(value) == "" {
		return "must not be empty"
	}
	if len(value) > 128 || strings.ContainsAny(value, " \t\r\n") {
		return "must be 1-128 characters without whitespace"
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return "must be 1-128 characters without whitespace"
		}
	}
	return ""
}

func validEmail(value string) bool {
	if len(value) < 3 || len(value) > 254 || strings.ContainsAny(value, " \t\r\n") {
		return false
	}
	at := strings.IndexByte(value, '@')
	if at <= 0 || at != strings.LastIndexByte(value, '@') {
		return false
	}
	domain := value[at+1:]
	dot := strings.LastIndexByte(domain, '.')
	return dot > 0 && dot < len(domain)-1
}

func validCurrency(value string) bool {
	if len(value) != 3 {
		return false
	}
	for _, r := range value {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

func requiredAmount(payload map[string]json.RawMessage) (int64, string, bool) {
	raw, ok := payload["amount_cents"]
	if !ok || string(raw) == "null" {
		return 0, "required", false
	}
	token := string(raw)
	if strings.HasPrefix(token, "-") {
		if canonicalUint(token[1:]) {
			return 0, "must be zero or greater", false
		}
		return 0, "must be an integer", false
	}
	if !canonicalUint(token) {
		return 0, "must be an integer", false
	}
	n, err := strconv.ParseInt(token, 10, 64)
	if err != nil {
		return 0, "must fit in int64", false
	}
	return n, "", true
}

func canonicalUint(token string) bool {
	if token == "0" {
		return true
	}
	if token == "" || token[0] < '1' || token[0] > '9' {
		return false
	}
	for i := 1; i < len(token); i++ {
		if token[i] < '0' || token[i] > '9' {
			return false
		}
	}
	return true
}
