//go:build windows

package update

// detectChannel always reports the portable channel in this personal fork:
// releases are shipped as a portable zip and the updater replaces the binary
// in place. This also keeps self-update working on machines that still carry
// the NSIS uninstall key from an upstream install (which would otherwise
// select the installer channel and wait for an installer asset we never ship).
func detectChannel() Channel {
	return ChannelPortable
}