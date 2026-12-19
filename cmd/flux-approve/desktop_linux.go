package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"flux/internal/approve"
	"github.com/godbus/dbus/v5"
)

const (
	action     = "org.omarchy.flux.sudo"
	authority  = "org.freedesktop.PolicyKit1.Authority"
	login      = "org.freedesktop.login1"
	properties = "org.freedesktop.DBus.Properties.GetAll"
)

type subject struct {
	Kind    string
	Details map[string]dbus.Variant
}

type decision struct {
	Authorized, Challenge bool
	Details               map[string]string
}

func eligible(o approve.Options) bool {
	tty := strings.TrimPrefix(o.TTY, "/dev/")
	id, err := strconv.ParseUint(strings.TrimPrefix(tty, "pts/"), 10, 32)
	return err == nil && tty == fmt.Sprintf("pts/%d", id) &&
		o.Service == "sudo" && o.RHost == "" &&
		o.UserUID > 0 && o.User == o.RUser && approve.ValidUser(o.User) &&
		(o.CallerUID == 0 || o.CallerUID == o.UserUID)
}

// Use the invoking process as polkit's subject. sudo itself can already
// be root. Pin the subject to its kernel start time and verify its UID.
func caller(parent, uid int) (subject, bool) {
	exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", parent))
	if err != nil || exe != "/usr/bin/sudo" {
		return subject{}, false
	}
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", parent))
	if err != nil {
		return subject{}, false
	}
	fields := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
	if len(fields) < 2 {
		return subject{}, false
	}
	pid, err := strconv.ParseUint(fields[1], 10, 32)
	if err != nil || pid <= 1 {
		return subject{}, false
	}
	path := fmt.Sprintf("/proc/%d", pid)
	raw, err := os.ReadFile(path + "/stat")
	if err != nil {
		return subject{}, false
	}
	fields = strings.Fields(string(raw[strings.LastIndexByte(string(raw), ')')+1:]))
	if len(fields) < 20 {
		return subject{}, false
	}
	start, err := strconv.ParseUint(fields[19], 10, 64)
	if err != nil || start == 0 {
		return subject{}, false
	}
	status, err := os.ReadFile(path + "/status")
	if err != nil || !strings.Contains(string(status), fmt.Sprintf("\nUid:\t%d\t%d\t%d\t%d\n", uid, uid, uid, uid)) {
		return subject{}, false
	}
	return subject{"unix-process", map[string]dbus.Variant{
		"pid":        dbus.MakeVariant(uint32(pid)),
		"start-time": dbus.MakeVariant(start),
		"uid":        dbus.MakeVariant(int32(uid)),
	}}, true
}

func sessionMatches(session map[string]dbus.Variant, audit uint32, manager bool) bool {
	typ := session["Type"].Value()
	if session["Remote"].Value() != false || session["Active"].Value() != true ||
		session["LockedHint"].Value() != false || (typ != "wayland" && typ != "x11") {
		return false
	}
	return audit != 0 && audit != ^uint32(0) && (session["Audit"].Value() == audit || manager)
}

// Applications started by the systemd user manager inherit its audit
// session. A direct ssh login has a separate audit session even on a PTY.
func localSession(ctx context.Context, conn *dbus.Conn, uid int) bool {
	user, err := os.ReadFile("/proc/self/loginuid")
	if err != nil || string(user) != strconv.Itoa(uid) {
		return false
	}
	raw, err := os.ReadFile("/proc/self/sessionid")
	if err != nil {
		return false
	}
	audit, err := strconv.ParseUint(string(raw), 10, 32)
	if err != nil {
		return false
	}
	var path dbus.ObjectPath
	manager := conn.Object(login, "/org/freedesktop/login1")
	if manager.CallWithContext(ctx, login+".Manager.GetUser", 0, uint32(uid)).Store(&path) != nil {
		return false
	}
	var display struct {
		ID   string
		Path dbus.ObjectPath
	}
	var value dbus.Variant
	if conn.Object(login, path).CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, login+".User", "Display").Store(&value) != nil || value.Store(&display) != nil || display.ID == "" {
		return false
	}
	var session map[string]dbus.Variant
	if conn.Object(login, display.Path).CallWithContext(ctx, properties, 0, login+".Session").Store(&session) != nil {
		return false
	}
	if sessionMatches(session, uint32(audit), false) {
		return true
	}
	var sessions []struct {
		ID         string
		UID        uint32
		Name, Seat string
		Path       dbus.ObjectPath
	}
	if manager.CallWithContext(ctx, login+".Manager.ListSessions", 0).Store(&sessions) != nil {
		return false
	}
	for _, s := range sessions {
		if s.UID != uint32(uid) || s.Seat != "" {
			continue
		}
		var info map[string]dbus.Variant
		if conn.Object(login, s.Path).CallWithContext(ctx, properties, 0, login+".Session").Store(&info) == nil &&
			info["Class"].Value() == "manager" && info["Audit"].Value() == uint32(audit) {
			return sessionMatches(session, uint32(audit), true)
		}
	}
	return false
}

func challenge(d decision) bool { return !d.Authorized && d.Challenge }

func desktop(ctx context.Context, conn *dbus.Conn, who subject, tty string) error {
	obj := conn.Object("org.freedesktop.PolicyKit1", "/org/freedesktop/PolicyKit1/Authority")
	details := map[string]string{"terminal": tty}
	check := func(c context.Context, flags uint32, id string) (decision, error) {
		var d decision
		err := obj.CallWithContext(c, authority+".CheckAuthorization", 0, who, action, details, flags, id).Store(&d)
		return d, err
	}
	probe, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	d, err := check(probe, 0, "")
	if err != nil || !challenge(d) {
		return errors.New("fresh authentication unavailable")
	}
	// Cancellation IDs are scoped to this private system-bus connection.
	const id = "flux-sudo"
	d, err = check(ctx, 1, id)
	if ctx.Err() != nil {
		cleanup, done := context.WithTimeout(context.Background(), time.Second)
		defer done()
		obj.CallWithContext(cleanup, authority+".CancelCheckAuthorization", 0, id)
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	if !d.Authorized || d.Challenge {
		return errDismissed
	}
	return nil
}

// promptLine names the phone only when a paired key file exists.
func promptLine(o approve.Options) string {
	if _, err := approve.ReadKey(o.KeyPath, o.KeyOwner); err != nil {
		return "Authenticate on the desktop."
	}
	return "Authenticate on the desktop or approve on your phone."
}

func authenticateSudo(ctx context.Context, o approve.Options, parent int) error {
	if !eligible(o) || os.Geteuid() != 0 {
		return approve.Run(ctx, o)
	}
	who, ok := caller(parent, o.UserUID)
	if !ok {
		return approve.Run(ctx, o)
	}
	conn, err := dbus.Connect("unix:path=/run/dbus/system_bus_socket", dbus.WithContext(ctx))
	if err != nil {
		return approve.Run(ctx, o)
	}
	defer conn.Close()
	probe, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	if !localSession(probe, conn, o.UserUID) {
		return approve.Run(ctx, o)
	}
	fmt.Fprintln(o.Out, promptLine(o))
	o.Out = nil
	return concurrent(ctx,
		func(c context.Context) error { return approve.Run(c, o) },
		func(c context.Context) error { return desktop(c, conn, who, o.TTY) },
	)
}
