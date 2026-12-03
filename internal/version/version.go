package version

// Default is the repository semantic version synchronized with the root VERSION file.
// Release builds may also override main.Version at link time via:
//
//	-ldflags "-X main.Version=<semver>"
const Default = "1.0.15"
