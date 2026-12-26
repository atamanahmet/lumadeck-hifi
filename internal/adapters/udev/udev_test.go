package udev

import (
	"errors"
	"strings"
	"testing"
)

const insertEvent = `UDEV  [100.1] change   /devices/pci/usb1/1-1/host0/target0:0:0/0:0:0:0/block/sr1 (block)
ACTION=change
DEVNAME=/dev/sr1
SUBSYSTEM=block
DISK_MEDIA_CHANGE=1
ID_CDROM_MEDIA=1

`

func newMonitor(dev string, err error) *Monitor {
	return &Monitor{path: "/dev/disk/by-id/usb-TEST", resolve: func(string) (string, error) { return dev, err }}
}

func count(m *Monitor, input string) int {
	ch := make(chan struct{}, 10)
	m.scan(strings.NewReader(input), ch)
	return len(ch)
}

func TestScanReportsMediaChangeOfTheConfiguredDrive(t *testing.T) {
	if got := count(newMonitor("/dev/sr1", nil), insertEvent); got != 1 {
		t.Errorf("events = %d, want 1", got)
	}
}

func TestScanFollowsTheDeviceNameAfterAReplug(t *testing.T) {
	if got := count(newMonitor("/dev/sr0", nil), insertEvent); got != 0 {
		t.Errorf("events for sr1 while the link points to sr0 = %d, want 0", got)
	}
}

func TestScanIgnoresOtherEvents(t *testing.T) {
	cases := map[string]string{
		"other action":  strings.Replace(insertEvent, "ACTION=change", "ACTION=add", 1),
		"no media flag": strings.Replace(insertEvent, "DISK_MEDIA_CHANGE=1\n", "", 1),
		"other device":  strings.Replace(insertEvent, "DEVNAME=/dev/sr1", "DEVNAME=/dev/sda", 1),
	}
	for name, in := range cases {
		if got := count(newMonitor("/dev/sr1", nil), in); got != 0 {
			t.Errorf("%s: events = %d, want 0", name, got)
		}
	}
}

func TestScanReportsTrayOpenAndEachEventOnce(t *testing.T) {
	tray := strings.Replace(insertEvent, "DISK_MEDIA_CHANGE=1", "DISK_EJECT_REQUEST=1", 1)

	got := count(newMonitor("/dev/sr1", nil), insertEvent+tray)

	if got != 2 {
		t.Errorf("events = %d, want 2", got)
	}
}

func TestScanHandlesAnEventWithoutATrailingBlankLine(t *testing.T) {
	if got := count(newMonitor("/dev/sr1", nil), strings.TrimSuffix(insertEvent, "\n\n")); got != 1 {
		t.Errorf("events = %d, want 1", got)
	}
}

func TestScanSkipsEventsWhenTheLinkCannotBeResolved(t *testing.T) {
	if got := count(newMonitor("", errors.New("gone")), insertEvent); got != 0 {
		t.Errorf("events = %d, want 0", got)
	}
}

func TestScanDropsASendWhenOneIsAlreadyWaiting(t *testing.T) {
	ch := make(chan struct{}, 1)

	newMonitor("/dev/sr1", nil).scan(strings.NewReader(insertEvent+insertEvent+insertEvent), ch)

	if len(ch) != 1 {
		t.Errorf("queued = %d, want 1", len(ch))
	}
}
