package services

import (
	"sync"
	"testing"

	"go-microservice/models"
)

func TestConcurrentCreateAndList(t *testing.T) {
	store := NewUserService()
	var clients sync.WaitGroup
	const count = 100
	for range count {
		clients.Add(1)
		go func() {
			defer clients.Done()
			store.Create(models.User{Name: "Ada", Email: "ada@example.test"})
			store.List()
		}()
	}
	clients.Wait()

	snapshot := store.List()
	if len(snapshot) != count {
		t.Fatalf("got %d users, want %d", len(snapshot), count)
	}
	for i, user := range snapshot {
		if want := i + 1; user.ID != want {
			t.Fatalf("user %d: got ID %d, want %d", i, user.ID, want)
		}
	}
}
