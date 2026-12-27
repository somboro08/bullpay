// Package events lets modules react to each other without importing each other.
// Handlers run inside the publisher's transaction, so effects are atomic.
package events

import "github.com/bullpay/api/internal/platform/store"

// Handler reacts to an event inside the current transaction.
type Handler func(tx store.Tx, topic string, payload any) error

// Bus is a synchronous publish/subscribe registry, configured at start-up.
type Bus struct{ handlers []Handler }

// Subscribe registers a handler for every topic.
func (b *Bus) Subscribe(h Handler) { b.handlers = append(b.handlers, h) }

// Publish calls the handlers in registration order.
func (b *Bus) Publish(tx store.Tx, topic string, payload any) error {
	for _, h := range b.handlers {
		if err := h(tx, topic, payload); err != nil {
			return err
		}
	}
	return nil
}
