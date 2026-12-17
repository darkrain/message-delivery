package worker

import (
	"testing"

	"github.com/darkrain/message-delivery/internal/delivery"
)

func TestAuthExchangeScope(t *testing.T) {
	for _, tc := range []struct {
		template, purpose, recipient string
		allowed                      bool
	}{
		{"auth_verification_code", "registration_verification", "email", true},
		{"auth_verification_code", "verification", "phone", true},
		{"auth_password_reset", "password_reset", "phone", true},
		{"auth_contact_changed", "security_notice", "email", true},
		{"auth_contact_changed", "security_notice", "phone", false},
		{"auth_password_reset", "verification", "email", false},
		{"notification_custom_html", "notification", "email", false},
	} {
		t.Run(tc.template+"/"+tc.purpose+"/"+tc.recipient, func(t *testing.T) {
			event := &delivery.RequestEvent{
				Template: tc.template, Purpose: tc.purpose, RecipientType: tc.recipient,
				Metadata: map[string]string{"locale": "fr", "brand": "iamfree", "presentation": "other"},
			}
			if got := scopeAuthRequest(event); got != tc.allowed {
				t.Fatalf("allowed = %v, want %v", got, tc.allowed)
			}
			if tc.allowed && (len(event.Metadata) != 2 || event.Metadata["locale"] != "fr" || event.Metadata["brand"] != "iamfree") {
				t.Fatalf("unexpected delivery metadata: %v", event.Metadata)
			}
		})
	}
}
