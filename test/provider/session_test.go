package provider_test

import "os"

// Browser-v1 session qualification was retired with that API. Modern native
// qualification belongs to the opt-in v2 harness in test/native.
func providerTemporaryBase() string { return os.TempDir() }
