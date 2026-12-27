# Verified tests — 2026-12-27

Go 1.25.5 Linux amd64, SDK v1.1.0; `go test -p=2 -count=1 -v ./...` succeeded (5 test functions: TCP AMS/ADS read with fragmented reply, mismatched invoke rejection, invalid configuration, HTTP health/form, binding/token lifecycle). `go build -p=2 -buildvcs=false .` succeeded. Test fixture was a loopback implementation of ADS read command 2, not a physical TwinCAT controller. No physical device, symbol discovery, platform installation, signed release or Docker build. Read-only index group/offset scalar scope.
