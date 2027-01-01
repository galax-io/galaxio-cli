package codegen

import "testing"

func TestIsSecretName(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]bool{
		"Authorization": true, "client_secret": true, "X-API-Key": true, "privateKey": true,
		"dbpassword": true, "JSESSIONID": true, "user": false, "keyId": false, "": false,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := IsSecretName(name); got != want {
				t.Errorf("IsSecretName(%q) = %v, want %v", name, got, want)
			}
		})
	}
}
