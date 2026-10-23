// Hook Dispatch sends signed webhooks from a bounded, local delivery queue.
package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"sync"
	"time"
)

type Delivery struct {
	ID       string          `json:"id"`
	Status   string          `json:"status"`
	Attempts int             `json:"attempts"`
	LastCode int             `json:"last_code"`
	Payload  json.RawMessage `json:"-"`
}

type Queue struct {
	mu                    sync.Mutex
	items                 map[string]*Delivery
	pending               chan string
	target, secret, token string
	client                *http.Client
}

func signature(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func (q *Queue) api(w http.ResponseWriter, r *http.Request) {
	if !hmac.Equal([]byte(r.Header.Get("Authorization")), []byte("Bearer "+q.token)) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/deliveries":
		q.enqueue(w, r)
	case r.Method == http.MethodGet && r.URL.Path == "/deliveries" && r.URL.Query().Get("id") != "":
		q.mu.Lock()
		defer q.mu.Unlock()
		delivery, ok := q.items[r.URL.Query().Get("id")]
		if !ok {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		json.NewEncoder(w).Encode(delivery)
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
}

func (q *Queue) enqueue(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
	if err != nil || !json.Valid(body) {
		http.Error(w, "expected JSON, maximum 64 KiB", http.StatusBadRequest)
		return
	}
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		http.Error(w, "ID generation failed", http.StatusInternalServerError)
		return
	}
	id := hex.EncodeToString(idBytes)
	q.mu.Lock()
	if len(q.items) >= 10000 {
		q.mu.Unlock()
		http.Error(w, "history limit reached; restart local service", http.StatusServiceUnavailable)
		return
	}
	q.items[id] = &Delivery{ID: id, Status: "queued", Payload: body}
	q.mu.Unlock()
	select {
	case q.pending <- id:
		w.WriteHeader(http.StatusAccepted)
		json.NewEncoder(w).Encode(map[string]string{"id": id})
	default:
		q.mu.Lock()
		delete(q.items, id)
		q.mu.Unlock()
		http.Error(w, "queue full", http.StatusServiceUnavailable)
	}
}

func (q *Queue) worker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-q.pending:
			q.deliver(ctx, id)
		}
	}
}

func (q *Queue) deliver(ctx context.Context, id string) {
	q.mu.Lock()
	delivery := q.items[id]
	body := append([]byte(nil), delivery.Payload...)
	q.mu.Unlock()
	defer func() {
		q.mu.Lock()
		delivery.Payload = nil
		q.mu.Unlock()
	}()

	for attempt := 1; attempt <= 4; attempt++ {
		q.mu.Lock()
		delivery.Attempts = attempt
		delivery.Status = "sending"
		q.mu.Unlock()

		request, err := http.NewRequestWithContext(ctx, http.MethodPost, q.target, bytes.NewReader(body))
		if err != nil {
			q.mu.Lock()
			delivery.Status = "failed"
			q.mu.Unlock()
			return
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("X-Delivery-ID", id)
		request.Header.Set("X-Webhook-Signature", signature(body, q.secret))
		response, err := q.client.Do(request)
		code := 0
		if err == nil {
			code = response.StatusCode
			io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
			response.Body.Close()
		}

		success := code >= 200 && code < 300
		retry := !success && attempt < 4 && (code == 0 || code == 429 || code >= 500)
		q.mu.Lock()
		delivery.LastCode = code
		switch {
		case success:
			delivery.Status = "delivered"
		case retry:
			delivery.Status = "retrying"
		default:
			delivery.Status = "failed"
		}
		q.mu.Unlock()
		if !retry {
			return
		}
		timer := time.NewTimer(time.Duration(1<<uint(attempt-1)) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func main() {
	target := os.Getenv("WEBHOOK_TARGET")
	secret, token := os.Getenv("WEBHOOK_SECRET"), os.Getenv("API_TOKEN")
	parsed, err := url.Parse(target)
	if err != nil || parsed.Host == "" || parsed.User != nil ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") || len(secret) < 16 || len(token) < 16 {
		log.Fatal("set WEBHOOK_TARGET and WEBHOOK_SECRET/API_TOKEN (at least 16 characters each)")
	}
	queue := &Queue{
		items: map[string]*Delivery{}, pending: make(chan string, 100),
		target: target, secret: secret, token: token,
		client: &http.Client{
			Timeout:       10 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go queue.worker(ctx)
	address := os.Getenv("LISTEN_ADDR")
	if address == "" {
		address = "127.0.0.1:8080"
	}
	server := &http.Server{
		Addr: address, Handler: http.HandlerFunc(queue.api),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(shutdown)
	}()
	fmt.Println("Hook Dispatch listening on", address)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
