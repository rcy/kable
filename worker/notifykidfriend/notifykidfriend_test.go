package notifykidfriend

import (
	"net/url"
	"testing"
)

func TestFriendRequestEmails(t *testing.T) {
	aLink := url.URL{Scheme: "https", Host: "example.com", Path: "/u/1"}
	bLink := url.URL{Scheme: "https", Host: "example.com", Path: "/u/2"}

	t.Run("recipient parent pending", func(t *testing.T) {
		subject, body := recipientParentEmail("A", "R", aLink, false)
		wantSubject := "A sent a friend request to your child, R"
		wantBody := "click here to view A: https://example.com/u/1"
		if subject != wantSubject {
			t.Errorf("subject = %q, want %q", subject, wantSubject)
		}
		if body != wantBody {
			t.Errorf("body = %q, want %q", body, wantBody)
		}
	})

	t.Run("recipient parent accepted", func(t *testing.T) {
		subject, body := recipientParentEmail("A", "R", aLink, true)
		wantSubject := "A accepted a friend request from your child, R"
		wantBody := "click here to view A: https://example.com/u/1"
		if subject != wantSubject {
			t.Errorf("subject = %q, want %q", subject, wantSubject)
		}
		if body != wantBody {
			t.Errorf("body = %q, want %q", body, wantBody)
		}
	})

	t.Run("sender parent pending", func(t *testing.T) {
		subject, body := senderParentEmail("A", "R", bLink, false)
		wantSubject := "your child, A, sent a friend request to R"
		wantBody := "click here to view R: https://example.com/u/2"
		if subject != wantSubject {
			t.Errorf("subject = %q, want %q", subject, wantSubject)
		}
		if body != wantBody {
			t.Errorf("body = %q, want %q", body, wantBody)
		}
	})

	t.Run("sender parent accepted", func(t *testing.T) {
		subject, body := senderParentEmail("A", "R", bLink, true)
		wantSubject := "your child, A, accepted a friend request from R"
		wantBody := "click here to view R: https://example.com/u/2"
		if subject != wantSubject {
			t.Errorf("subject = %q, want %q", subject, wantSubject)
		}
		if body != wantBody {
			t.Errorf("body = %q, want %q", body, wantBody)
		}
	})
}
