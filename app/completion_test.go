package app

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func TestDeliveryCompletionSharesTheOrdinaryBudget(t *testing.T) {
	host := &queuedHost{}
	d := (&Application{host: host}).Delivery()
	rights, err := d.Reserve(2)
	if err != nil {
		t.Fatal(err)
	}
	slot := d.NewLatest()
	d.PostLatest(slot, func() {})
	for range PostLimit - 2 {
		if !d.Post(func() {}) {
			t.Fatal("ordinary capacity lost")
		}
	}
	if d.Post(func() {}) {
		t.Fatal("Post stole reserved capacity")
	}
	if _, err := d.Reserve(1); !errors.Is(err, ErrDeliveryFull) {
		t.Fatalf("Reserve = %v", err)
	}
	ran := 0
	for _, c := range rights {
		if !c.Publish(func() { ran++ }) {
			t.Fatal("reserved completion refused")
		}
	}
	if rights[0].Publish(func() {}) {
		t.Fatal("right published twice")
	}
	host.run()
	if ran != 2 {
		t.Fatalf("ran %d callbacks", ran)
	}
	for _, c := range rights {
		select {
		case <-c.Done():
		default:
			t.Fatal("consumption not acknowledged")
		}
		if c.Err() != nil {
			t.Fatal(c.Err())
		}
	}
	if _, err := d.Reserve(PostLimit); err != nil {
		t.Fatal(err)
	}
}

func TestDeliveryCompletionReservationIsAtomicAndRevocationPermanent(t *testing.T) {
	host := &queuedHost{}
	d := (&Application{host: host}).Delivery()
	rights, err := d.Reserve(PostLimit - 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Reserve(2); !errors.Is(err, ErrDeliveryFull) {
		t.Fatal(err)
	}
	last, err := d.Reserve(1)
	if err != nil {
		t.Fatal("partial reservation leaked capacity", err)
	}
	if !last[0].Publish(func() { t.Error("revoked callback ran") }) || !last[0].Cancel() {
		t.Fatal("revocation failed")
	}
	fresh, err := d.Reserve(1)
	if err != nil {
		t.Fatal(err)
	}
	if last[0].Publish(func() { t.Error("old token reached a new right") }) || last[0].Cancel() {
		t.Fatal("old token revived")
	}
	if !errors.Is(last[0].Err(), ErrCompletionCanceled) {
		t.Fatal(last[0].Err())
	}
	fresh[0].Publish(func() {})
	host.run()
	for _, c := range rights {
		c.Cancel()
	}
}

func TestDeliveryCompletionCapacityReturnsAfterCallback(t *testing.T) {
	host := &queuedHost{}
	d := (&Application{host: host}).Delivery()
	rights, err := d.Reserve(PostLimit)
	if err != nil {
		t.Fatal(err)
	}
	rights[0].Publish(func() {
		if d.Post(func() {}) {
			t.Error("executing completion capacity returned early")
		}
		if rights[0].Cancel() {
			t.Error("canceled executing callback")
		}
		select {
		case <-rights[0].Done():
			t.Error("Done before callback returned")
		default:
		}
	})
	host.run()
	if !d.Post(func() {}) {
		t.Fatal("callback retained capacity")
	}
}

func TestDeliveryCompletionConcurrentPublishCancelAndLoopFailure(t *testing.T) {
	for range 100 {
		host := &queuedHost{}
		d := (&Application{host: host}).Delivery()
		rights, err := d.Reserve(1)
		if err != nil {
			t.Fatal(err)
		}
		c := rights[0]
		var ran atomic.Int32
		var wg sync.WaitGroup
		wg.Go(func() { c.Publish(func() { ran.Add(1) }) })
		wg.Go(func() { c.Cancel() })
		wg.Wait()
		host.run()
		<-c.Done()
		if ran.Load() > 1 {
			t.Fatal("duplicate callback")
		}
	}
	d := new(Delivery)
	fault := errors.New("native loop failed")
	d.bindReliable(func(func()) error { return fault }, &wakeState{})
	rights, err := d.Reserve(2)
	if err != nil {
		t.Fatal(err)
	}
	rights[0].Publish(func() { t.Error("failed wake ran") })
	for _, c := range rights {
		<-c.Done()
		if !errors.Is(c.Err(), fault) {
			t.Fatal(c.Err())
		}
	}
	if _, err := d.Reserve(1); !errors.Is(err, ErrDeliveryClosed) {
		t.Fatal(err)
	}
}

func TestDeliveryCompletionPanicReturnsCapacityAndRequeuesRemainder(t *testing.T) {
	host := &queuedHost{}
	d := (&Application{host: host}).Delivery()
	rights, err := d.Reserve(2)
	if err != nil {
		t.Fatal(err)
	}
	rights[0].Publish(func() { panic("callback") })
	ran := false
	rights[1].Publish(func() { ran = true })
	func() {
		defer func() {
			if recover() == nil {
				t.Error("missing panic")
			}
		}()
		host.run()
	}()
	<-rights[0].Done()
	host.run()
	if !ran {
		t.Fatal("remainder lost")
	}
}

func TestDeliveryCompletionCountsTheUnstartedDrainRemainder(t *testing.T) {
	host := &queuedHost{}
	d := (&Application{host: host}).Delivery()
	d.Post(func() {
		if _, err := d.Reserve(2); !errors.Is(err, ErrDeliveryFull) {
			t.Error("drain remainder did not count", err)
		}
		rights, err := d.Reserve(1)
		if err != nil {
			t.Fatal(err)
		}
		rights[0].Cancel()
	})
	for range PostLimit - 1 {
		if !d.Post(func() {}) {
			t.Fatal("capacity under limit refused")
		}
	}
	host.run()
}

func TestDeliveryCloseDoesNotCompleteAnExecutingCallback(t *testing.T) {
	host := &queuedHost{}
	application := &Application{host: host}
	d := application.Delivery()
	rights, err := d.Reserve(2)
	if err != nil {
		t.Fatal(err)
	}
	rights[0].Publish(func() {
		application.closeDelivery()
		select {
		case <-rights[0].Done():
			t.Error("close completed executing callback")
		default:
		}
		if rights[0].Cancel() {
			t.Error("close made executing callback revocable")
		}
		<-rights[1].Done()
		if !errors.Is(rights[1].Err(), ErrDeliveryClosed) {
			t.Error(rights[1].Err())
		}
	})
	host.run()
	<-rights[0].Done()
	if rights[0].Err() != nil {
		t.Fatal(rights[0].Err())
	}
}
