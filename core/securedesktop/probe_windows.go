package securedesktop

import (
	"fmt"
	"os"
)

// Probe checks both broker identity and the current interactive session. A frame
// probe validates pixels in memory only; it never writes a desktop screenshot.
func Probe(frame bool) (response, error) {
	exe, err := os.Executable()
	if err != nil {
		return response{}, err
	}
	digest, err := imageDigest(exe)
	if err != nil {
		return response{}, err
	}
	session, err := sessionID()
	if err != nil {
		return response{}, err
	}
	channel, op := "status", "ping"
	if frame {
		channel, op = "capture", "monitors"
	}
	client := rpcClient{session: session, digest: digest, channel: channel}
	defer client.Close()
	reply, _, err := client.call(request{Op: op})
	if err != nil || !frame {
		return reply, err
	}
	if !validMonitors(reply.Monitors) {
		return response{}, fmt.Errorf("invalid broker monitors")
	}
	image, pixels, err := client.call(request{Op: "frame", Monitor: 0})
	if err != nil {
		return response{}, err
	}
	if len(pixels) != image.Bytes {
		return response{}, fmt.Errorf("incomplete broker frame")
	}
	image.Monitors = reply.Monitors
	return image, nil
}
