package bus

import "testing"

func TestPublishReachesSubscribers(t *testing.T) {
	b := New()
	a, cancelA := b.Subscribe()
	c, cancelC := b.Subscribe()
	defer cancelC()

	b.Publish(TopicAgenda)

	if got := <-a; got != TopicAgenda {
		t.Fatalf("subscriber a got %q", got)
	}
	if got := <-c; got != TopicAgenda {
		t.Fatalf("subscriber c got %q", got)
	}

	cancelA()
	cancelA() // must be safe to call twice
	if _, ok := <-a; ok {
		t.Fatal("channel a should be closed after cancel")
	}
	b.Publish(TopicWeather) // must not panic on the cancelled subscriber
	if got := <-c; got != TopicWeather {
		t.Fatalf("subscriber c got %q", got)
	}
}

func TestPublishDoesNotBlockOnSlowSubscriber(_ *testing.T) {
	b := New()
	_, cancel := b.Subscribe()
	defer cancel()
	for i := 0; i < 1000; i++ {
		b.Publish(TopicAgenda)
	}
}
