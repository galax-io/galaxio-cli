package codegen

import "testing"

func TestSettingName(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		variable string
		fallback string
		want     string
		env      string
	}{
		{name: "no variable", fallback: "token", want: "token", env: "TOKEN"},
		{name: "a variable keeps its name", variable: "service_user_PAT", fallback: "token", want: "serviceUserPat", env: "SERVICE_USER_PAT"},
		{name: "the fallback of an API key", fallback: "xApiKey", want: "xApiKey", env: "X_API_KEY"},
		{name: "a variable of the system", variable: "user", fallback: "basicUsername", want: "authUser", env: "AUTH_USER"},
		{name: "a variable whose environment is of the system", variable: "user_name", fallback: "basicUsername", want: "userName", env: "USER_NAME"},
		{name: "a root of the properties of the JVM", variable: "path", fallback: "token", want: "authPath", env: "AUTH_PATH"},
		{name: "a keyword of the configuration", variable: "include", fallback: "token", want: "authInclude", env: "AUTH_INCLUDE"},
		{name: "a setting of the template", variable: "baseUrl", fallback: "token", want: "authBaseUrl", env: "AUTH_BASE_URL"},
		{name: "letters beyond ASCII", variable: "токен", fallback: "token", want: "token", env: "TOKEN"},
		{name: "a digit first", variable: "1st", fallback: "token", want: "token", env: "TOKEN"},
		{name: "nothing to name", variable: "--", fallback: "jwtSecret", want: "jwtSecret", env: "JWT_SECRET"},
		{name: "a fallback of the system", fallback: "path", want: "authPath", env: "AUTH_PATH"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := SettingName(tt.variable, tt.fallback)

			if got != tt.want {
				t.Errorf("SettingName(%q, %q) = %q, want %q", tt.variable, tt.fallback, got, tt.want)
			}
			if env := EnvName(got); env != tt.env {
				t.Errorf("EnvName(%q) = %q, want %q", got, env, tt.env)
			}
		})
	}
}
