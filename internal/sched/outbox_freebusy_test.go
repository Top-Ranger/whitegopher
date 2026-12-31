package sched

import (
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/store"
)

func TestHandleOutboxRejectsPostedFreeBusyReply(t *testing.T) {
	body := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nMETHOD:REPLY\r\nBEGIN:VFREEBUSY\r\nUID:fb1\r\n" +
		"DTSTAMP:20260101T000000Z\r\nDTSTART:20260310T000000Z\r\nDTEND:20260311T000000Z\r\n" +
		"ORGANIZER:mailto:bob@example.com\r\nATTENDEE:mailto:alice@example.com\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n")
	svc := &Service{}
	_, err := svc.HandleOutbox(store.User{Username: "alice", Email: "alice@example.com"}, body, nil)
	if err != ErrInvalidMessage {
		t.Fatalf("error = %v, want ErrInvalidMessage", err)
	}
}
