// Command users is a mock service backed by MongoDB. It also consumes the order.created events
// that orders publishes to RabbitMQ, and shows the latest at /users/events.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/x/mongo/driver/connstring"
)

var commit = "unknown" // set at build time

type user struct {
	ID   int    `bson:"_id" json:"id"`
	Name string `bson:"name" json:"name"`
}

func main() {
	// The database is part of the URL: each environment has its own on the shared server.
	url, err := connstring.ParseAndValidate(os.Getenv("MONGO_URL"))
	if err != nil || url.Database == "" {
		log.Fatalf("MONGO_URL must name a database: %v", err)
	}
	client, err := mongo.Connect(options.Client().ApplyURI(url.Original))
	if err != nil {
		log.Fatal(err)
	}
	users := client.Database(url.Database).Collection("users")
	events := &recentEvents{}
	go consume(context.Background(), os.Getenv("RABBITMQ_URL"), os.Getenv("ORDER_EVENTS_QUEUE"), events)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"service": "users", "commit": commit}); err != nil {
			log.Printf("writing response: %v", err)
		}
	})
	// Ready only once MongoDB answers, so the environment is not Ready too early.
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := client.Ping(ctx, nil); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /users", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		list, err := all(ctx, users)
		if err != nil {
			log.Printf("listing users: %v", err)
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"commit": commit, "users": list}); err != nil {
			log.Printf("writing response: %v", err)
		}
	})
	mux.HandleFunc("GET /users/events", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"events": events.list()}); err != nil {
			log.Printf("writing response: %v", err)
		}
	})
	srv := &http.Server{Addr: ":8080", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}

func all(ctx context.Context, c *mongo.Collection) ([]user, error) {
	cur, err := c.Find(ctx, bson.D{})
	if err != nil {
		return nil, err
	}
	list := []user{}
	if err := cur.All(ctx, &list); err != nil {
		return nil, err
	}
	return list, nil
}

const keepEvents = 20

// recentEvents holds the latest events, newest first.
type recentEvents struct {
	mu     sync.Mutex
	events []json.RawMessage
}

func (e *recentEvents) add(event json.RawMessage) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append([]json.RawMessage{event}, e.events...)
	if len(e.events) > keepEvents {
		e.events = e.events[:keepEvents]
	}
}

func (e *recentEvents) list() []json.RawMessage {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]json.RawMessage{}, e.events...)
}

// consume reads the queue until ctx ends, reconnecting every few seconds: the broker may start
// after this service, or restart.
func consume(ctx context.Context, url, queue string, events *recentEvents) {
	if url == "" || queue == "" {
		log.Print("RABBITMQ_URL or ORDER_EVENTS_QUEUE is not set; not consuming events")
		return
	}
	for {
		err := consumeOnce(ctx, url, queue, events)
		if ctx.Err() != nil {
			return
		}
		log.Printf("consuming %s: %v; retrying", queue, err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func consumeOnce(ctx context.Context, url, queue string, events *recentEvents) error {
	conn, err := amqp.Dial(url)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // closing after use
	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	if _, err := ch.QueueDeclare(queue, true, false, false, false, nil); err != nil {
		return err
	}
	deliveries, err := ch.ConsumeWithContext(ctx, queue, "users", true, false, false, false, nil)
	if err != nil {
		return err
	}
	log.Printf("consuming %s", queue)
	for d := range deliveries {
		if json.Valid(d.Body) {
			events.add(json.RawMessage(d.Body))
		}
	}
	return errors.New("connection closed")
}
