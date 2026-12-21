// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package logwatch

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/netip"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	sshPAMMatchWindow = 30 * time.Second
	sshJournalTimeout = 15 * time.Second
	sshJournalMaxSize = 16 << 20
)

var (
	sshJournalAccepted = regexp.MustCompile("^Accepted ([^ ]+) for ([^ ]+) from ([^ ]+) port [0-9]+ ssh2(?:: (.+))?$")
	sshJournalPAMOpen  = regexp.MustCompile(`^pam_unix\(sshd:session\): session opened for user ([^ ()]+)(\(uid=[0-9]+\))? by ([^ ()]*)\(uid=[0-9]+\)$`)
)

type sshProcess struct {
	bootID string
	pid    string
}

type sshAuthEvent struct {
	process     sshProcess
	at          time.Time
	user        string
	pamRow      string
	pamInput    string
	source      netip.Addr
	fingerprint string
}

// Use journal-assigned process metadata. Identifier and PID fields supplied by
// a syslog message cannot independently identify an sshd process.
func readSSHJournal(day reportDay) []sshAuthEvent {
	ctx, cancel := context.WithTimeout(context.Background(), sshJournalTimeout)
	defer cancel()

	// #nosec G204 -- the executable and filters are fixed and time bounds are formatted integers.
	command := exec.CommandContext(ctx, "/usr/bin/journalctl",
		"--quiet", "--no-pager", "--output=json", "--output-fields=MESSAGE,_PID,_BOOT_ID,_HOSTNAME,SYSLOG_TIMESTAMP",
		"--since=@"+strconv.FormatInt(day.start.Add(-sshPAMMatchWindow).Unix(), 10),
		"--until=@"+strconv.FormatInt(day.end.Add(sshPAMMatchWindow).Unix(), 10),
		"--case-sensitive=yes", "--grep=^(Accepted |pam_unix\\(sshd:session\\): session opened for user )",
		"_UID=0", "_EXE=/usr/sbin/sshd", "_EXE=/usr/lib/openssh/sshd-session", "_EXE=/usr/libexec/openssh/sshd-session",
	)
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil
	}
	if err := command.Start(); err != nil {
		return nil
	}

	limited := io.LimitedReader{R: stdout, N: sshJournalMaxSize}
	events, ok := parseSSHJournal(&limited, day.hostname)
	if !ok || limited.N == 0 {
		cancel()
	}
	if command.Wait() != nil || !ok || limited.N == 0 {
		return nil
	}
	return events
}

func parseSSHJournal(reader io.Reader, hostname string) ([]sshAuthEvent, bool) {
	scanner := bufio.NewScanner(reader)
	var events []sshAuthEvent
	for scanner.Scan() {
		var entry map[string]string
		if err := json.Unmarshal(scanner.Bytes(), &entry); err != nil {
			return nil, false
		}
		if entry["_HOSTNAME"] != hostname {
			continue
		}
		micros, timeErr := strconv.ParseInt(entry["__REALTIME_TIMESTAMP"], 10, 64)
		pid, pidErr := strconv.ParseUint(entry["_PID"], 10, 32)
		bootID := entry["_BOOT_ID"]
		if timeErr != nil || pidErr != nil || pid == 0 || bootID == "" {
			return nil, false
		}
		event := sshAuthEvent{
			process: sshProcess{bootID: bootID, pid: entry["_PID"]},
			at:      time.UnixMicro(micros),
		}
		message := entry["MESSAGE"]
		if fields := sshJournalAccepted.FindStringSubmatch(message); fields != nil {
			event.user = fields[2]
			if address, err := netip.ParseAddr(fields[3]); err == nil && address.Zone() == "" {
				event.source = address.Unmap()
			}
			if details := strings.Fields(fields[4]); fields[1] == "publickey" && len(details) == 2 {
				event.fingerprint = details[1]
			}
		} else if fields := sshJournalPAMOpen.FindStringSubmatch(message); fields != nil {
			event.user = fields[1]
			event.pamRow = fields[1] + fields[2]
			if fields[3] != "" {
				event.pamRow += " by " + fields[3]
			}
			if stamp := strings.TrimSpace(entry["SYSLOG_TIMESTAMP"]); stamp != "" {
				event.pamInput = stamp + " " + hostname + " " + entry["_PID"] + " " + message
			}
		} else {
			// Partial evidence must not drive suppression.
			return nil, false
		}
		events = append(events, event)
	}
	return events, scanner.Err() == nil
}
