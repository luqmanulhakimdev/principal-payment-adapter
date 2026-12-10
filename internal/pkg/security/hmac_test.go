package security

import "testing"

func TestHMACSHA256SignAndVerify(t *testing.T) {
	secret := "test-secret"
	payload := []byte(`{"eventId":"EVT-1","reference":"TRX-1","status":"SUCCESS","amount":60000}`)

	sig := SignHMACSHA256(secret, payload)
	if sig == "" {
		t.Fatal("expected non-empty signature")
	}
	if !VerifyHMACSHA256(secret, payload, sig) {
		t.Fatal("expected signature to verify")
	}
	if VerifyHMACSHA256(secret, []byte(`{"tampered":true}`), sig) {
		t.Fatal("expected tampered payload to fail verification")
	}
	if VerifyHMACSHA256("wrong-secret", payload, sig) {
		t.Fatal("expected wrong secret to fail verification")
	}
	if VerifyHMACSHA256(secret, payload, "not-hex") {
		t.Fatal("expected invalid hex to fail verification")
	}
}
