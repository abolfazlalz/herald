package herald

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/abolfazlalz/herald/internal/acknowledge"
	"github.com/abolfazlalz/herald/internal/message"
)

func TestConcurrentAcknowledgements(t *testing.T) {
	herald, err := New(newReconnectTransport(), &Option{Logger: NewDiscardLogs()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	consumerDone := make(chan struct{})
	go func() {
		defer close(consumerDone)
		for {
			select {
			case <-ctx.Done():
				return
			case envelope := <-herald.sendMessageChan:
				ack, err := acknowledge.InitiateAcknowledge("peer", herald.ID(), envelope.CorrelationID, "OK")
				if err != nil {
					t.Error(err)
					return
				}
				for range 2 {
					if err := handleAck()(ctx, herald, ack); err != nil {
						t.Error(err)
						return
					}
				}
			}
		}
	}()
	var senders sync.WaitGroup
	start := make(chan struct{})
	for range 32 {
		senders.Go(func() {
			<-start
			for range 64 {
				envelope := message.NewEnvelope(message.EventMessage, herald.ID(), "peer", []byte("payload"))
				if err := herald.sendAndWait(ctx, envelope, time.Second); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	close(start)
	senders.Wait()
	cancel()
	<-consumerDone
	herald.mu.RLock()
	defer herald.mu.RUnlock()
	if len(herald.pending) != 0 {
		t.Fatalf("acknowledged messages still pending: %d", len(herald.pending))
	}
}

func TestAcknowledgementTimeoutCancellationAndLateDelivery(t *testing.T) {
	for _, cancelBeforeSend := range []bool{false, true} {
		herald, err := New(newReconnectTransport(), &Option{Logger: NewDiscardLogs()})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		expected := ErrAckTimeout
		if cancelBeforeSend {
			cancel()
			expected = context.Canceled
		}
		envelope := message.NewEnvelope(message.EventMessage, herald.ID(), "peer", nil)
		if err := herald.sendAndWait(ctx, envelope, time.Millisecond); err != expected {
			t.Fatalf("sendAndWait = %v, want %v", err, expected)
		}
		cancel()
		ack, err := acknowledge.InitiateAcknowledge("peer", herald.ID(), envelope.CorrelationID, "OK")
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := handleAck()(t.Context(), herald, ack); err != nil {
				t.Fatal(err)
			}
		}
		if len(herald.pending) != 0 {
			t.Fatal("late acknowledgement was not removed")
		}
	}
}
