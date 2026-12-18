package config

const (
	// urlEnv is the variable holding the base URL of the UniFi console.
	urlEnv = "UNIFI_URL"
	// tlsNameEnv is the name to expect in the console's certificate, for
	// certificates that do not cover the address in urlEnv.
	tlsNameEnv = "UNIFI_TLS_NAME"

	// APIKeyFile holds the key created on the console.
	APIKeyFile = "unifi_api_key"
)

// upstreamSecrets are the files in SECRETS_DIR needed to talk to the console.
var upstreamSecrets = []string{APIKeyFile}
