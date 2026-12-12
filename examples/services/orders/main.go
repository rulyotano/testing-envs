// Command orders is a mock service backed by PostgreSQL and RabbitMQ. It calls the users service.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"
)

var commit = "unknown" // set at build time

type order struct {
	ID   int    `json:"id"`
	Item string `json:"item"`
	User string `json:"user"`
}

func main() {
	db, err := pgxpool.New(context.Background(), os.Getenv("POSTGRES_URL"))
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"service": "orders", "commit": commit}); err != nil {
			log.Printf("writing response: %v", err)
		}
	})
	// Ready only once Postgres answers, so the environment is not Ready too early.
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /orders", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		orders, err := list(ctx, db)
		if err == nil {
			err = publish(ctx)
		}
		if err != nil {
			log.Printf("listing orders: %v", err)
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		body := map[string]any{"commit": commit, "orders": orders, "rabbitmq": "ok"}
		if err := json.NewEncoder(w).Encode(body); err != nil {
			log.Printf("writing response: %v", err)
		}
	})
	srv := &http.Server{Addr: ":8080", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}

func list(ctx context.Context, db *pgxpool.Pool) ([]order, error) {
	names, err := userNames(ctx)
	if err != nil {
		return nil, fmt.Errorf("calling users: %w", err)
	}
	rows, err := db.Query(ctx, "SELECT id, item, user_id FROM orders ORDER BY id")
	if err != nil {
		return nil, fmt.Errorf("querying orders: %w", err)
	}
	defer rows.Close()
	orders := []order{}
	for rows.Next() {
		var o order
		var userID int
		if err := rows.Scan(&o.ID, &o.Item, &userID); err != nil {
			return nil, fmt.Errorf("reading order: %w", err)
		}
		o.User = names[userID]
		orders = append(orders, o)
	}
	return orders, rows.Err()
}

func userNames(ctx context.Context) (map[int]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://users/users", nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck // read-only body
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	var body struct {
		Users []struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"users"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	names := make(map[int]string, len(body.Users))
	for _, u := range body.Users {
		names[u.ID] = u.Name
	}
	return names, nil
}

// publish proves the broker works. A mock can afford one connection per request.
func publish(ctx context.Context) error {
	conn, err := amqp.Dial(os.Getenv("RABBITMQ_URL"))
	if err != nil {
		return fmt.Errorf("connecting to rabbitmq: %w", err)
	}
	defer conn.Close() //nolint:errcheck // closing after use
	ch, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("opening channel: %w", err)
	}
	q, err := ch.QueueDeclare("orders-listed", true, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("declaring queue: %w", err)
	}
	return ch.PublishWithContext(ctx, "", q.Name, false, false, amqp.Publishing{Body: []byte("listed")})
}
