package registry

import (
	"sync"
	"testing"
	"time"
)

func TestConcurrentPeerHeartbeatSnapshots(t *testing.T) {
	registry := NewPeerRegistry()
	registry.Add("peer", []byte("public"), "route")
	start := make(chan struct{})
	var workers sync.WaitGroup
	workers.Go(func() {
		<-start
		for range 10000 {
			registry.UpdateLastOnline("peer")
			registry.ChangePeerStatus("peer", PeerStatusConnected)
		}
	})
	for range 4 {
		workers.Go(func() {
			<-start
			for range 10000 {
				for _, peer := range registry.Peers() {
					if time.Since(peer.LastOnline) > time.Hour {
						t.Error("active peer expired")
						return
					}
				}
				peer, ok := registry.PeerByID("peer")
				if !ok || peer.Status == PeerStatusDisconnected {
					t.Error("active peer missing or disconnected")
					return
				}
			}
		})
	}
	close(start)
	workers.Wait()
}

func TestPeerSnapshotsDoNotExposeRegistryState(t *testing.T) {
	registry := NewPeerRegistry()
	registry.Add("peer", []byte("public"), "route")
	wait := registry.Wait("peer")
	before, _ := registry.PeerByID("peer")
	for _, snapshot := range []*Peer{before, registry.Peers()["peer"]} {
		snapshot.LastOnline = time.Time{}
		snapshot.Status = PeerStatusDisconnected
		snapshot.PublicKey[0] = 'X'
		snapshot.WaitList[0] = nil
	}
	current, ok := registry.PeerByID("peer")
	if !ok || current.LastOnline.IsZero() || current.Status != PeerStatusConnecting || string(current.PublicKey) != "public" || current.WaitList[0] != wait {
		t.Fatalf("snapshot mutation changed registry: %+v", current)
	}
	registry.ChangePeerStatus("peer", PeerStatusConnected)
	select {
	case <-wait:
	case <-time.After(time.Second):
		t.Fatal("snapshot mutation changed connection notification")
	}
	if peer, ok := registry.PeerByID("missing"); ok || peer != nil {
		t.Fatalf("unknown peer = %+v, %v", peer, ok)
	}
}
