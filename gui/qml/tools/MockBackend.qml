import QtQuick

// A stand-in for a host backend that serves state from fixture.json. The
// snapshot harness uses it. It follows the backend contract in README.md.
// fixture.pairing holds sample devices with an open pairing for the view
// tests and the snapshots.
// A negative "time" or "lastSeen" value means that many seconds before
// now. Loading the fixture needs QML_XHR_ALLOW_FILE_READ=1.
QtObject {
  id: root

  property bool connected: true
  property bool attempted: true
  property var state: ({})
  property var fixture: ({})
  property bool ready: false
  property var calls: []
  // Each call as {method, params}, for the view tests.
  property var requests: []
  // Errors by method name. A call of such a method gets the error.
  property var failures: ({})

  readonly property var devices: state.devices || []
  readonly property var clipboard: state.clipboard || []
  readonly property var transfers: state.transfers || []
  readonly property var commands: state.commands || []
  readonly property var settings: state.settings || ({})
  readonly property var selfDevice: state.self || ({})

  signal toast(string text)

  function fixTimes(v) {
    var now = Math.floor(Date.now() / 1000)
    if (Array.isArray(v)) return v.map(fixTimes)
    if (v && typeof v === "object") {
      var out = {}
      for (var k in v) {
        var x = v[k]
        if ((k === "time" || k === "lastSeen") && typeof x === "number" && x < 0) out[k] = now + x
        else out[k] = fixTimes(x)
      }
      return out
    }
    return v
  }

  // Replaces one device in the state with fn(device).
  function updateDevice(id, fn) {
    var s = JSON.parse(JSON.stringify(state))
    for (var i = 0; i < s.devices.length; i++) if (s.devices[i].id === id) s.devices[i] = fn(s.devices[i])
    state = s
  }

  function setState(fn) {
    var s = JSON.parse(JSON.stringify(state))
    fn(s)
    state = s
  }

  function call(method, params, cb) {
    calls.push(method)
    requests.push({ method: method, params: params || {} })
    if (Object.prototype.hasOwnProperty.call(failures, method)) {
      var err = failures[method]
      if (cb) Qt.callLater(function () { try { cb(err, null) } catch (e) {} })
      return
    }
    var result = {}
    if (method === "sms.thread") result = { messages: fixTimes((fixture.threads || {})[String(params.thread)] || []) }
    else if (method === "sms.send") {
      // Like fluxd, the message waits in the outbox of the device until the
      // phone reports it. The thread is the conversation with only the
      // address, or -1.
      updateDevice(params.device, function (d) {
        var address = (params.addresses || [])[0] || ""
        var c = (d.conversations || []).find(function (x) { return (x.addresses || []).length === 1 && x.addresses[0] === address })
        d.outbox = (d.outbox || []).concat([{ thread: c ? c.thread : -1, address: address, body: params.body, time: Math.floor(Date.now() / 1000), outgoing: true, pending: true, failed: false }])
        return d
      })
    }
    // Like fluxd, a sent text and a sent link go to the history.
    else if (method === "clipboard.send" && params.text) setState(function (s) {
      s.clipboard = [{ id: "s" + Date.now(), text: params.text, dir: "out", device: params.device, deviceName: "this pc", time: Math.floor(Date.now() / 1000) }].concat(s.clipboard || [])
    })
    else if (method === "share.url") setState(function (s) {
      s.clipboard = [{ id: "s" + Date.now(), text: params.url, dir: "out", device: params.device, deviceName: "this pc", source: "link", time: Math.floor(Date.now() / 1000) }].concat(s.clipboard || [])
    })
    else if (method === "clipboard.search") result = clipboard.filter(e => ((e.text || "") + " " + (e.deviceName || "")).toLowerCase().indexOf((params.text || "").toLowerCase()) >= 0)
    else if (method === "clipboard.pin" || method === "clipboard.unpin") setState(function(s) { s.clipboard.forEach(e => { if (e.id === params.id) e.pinned = method === "clipboard.pin" }) })
    else if (method === "clipboard.delete") setState(function(s) { s.clipboard = (s.clipboard || []).filter(e => e.id !== params.id) })
    else if (method === "clipboard.clear") setState(function(s) { s.clipboard = params && params.all ? [] : (s.clipboard || []).filter(e => e.pinned) })
    else if (method === "device.settings.set") setState(function(s) {
      s.settings.deviceRules = s.settings.deviceRules || {}
      s.settings.deviceRules[params.device] = s.settings.deviceRules[params.device] || {}
      s.settings.deviceRules[params.device][params.key] = params.value
    })
    else if (method === "transfer.cancel") setState(function(s) { s.transfers.forEach(t => { if (t.id === params.id) t.state = "canceled" }) })
    else if (method === "notification.dismissAll") {
      var n = 0
      updateDevice(params.device, function (d) {
        var keep = (d.notifications || []).filter(function (x) { return x.dismissable === false })
        n = (d.notifications || []).length - keep.length
        d.notifications = keep
        return d
      })
      result = { dismissed: n }
    }
    // Like fluxd, a connect by address returns the device that answered.
    else if (method === "pair.address") result = { device: "c0ffee00000000000000000000000add", name: "Pixel by address" }
    else if (method === "webcam.stop") setState(function (s) { s.webcam = null })
    else if (method === "runner.select") setState(function (s) { if (s.webcamRunner) s.webcamRunner.selectedCamera = params.device })
    else if (method === "runner.record") setState(function (s) {
      if (!s.webcamRunner) return
      s.webcamRunner.state = "recording"
      s.webcamRunner.startedAt = Date.now()
      s.webcamRunner.error = ""
    })
    else if (method === "runner.record.stop") setState(function (s) {
      if (!s.webcamRunner) return
      s.webcamRunner.state = "preview"
      s.webcamRunner.width = 1280
      s.webcamRunner.height = 720
      s.webcamRunner.fps = 30
      s.webcamRunner.duration = 5.0
    })
    else if (method === "runner.record.cancel" || method === "runner.discard") setState(function (s) {
      if (!s.webcamRunner) return
      s.webcamRunner.state = "idle"
      s.webcamRunner.clipPath = ""
      s.webcamRunner.previewPath = ""
      s.webcamRunner.error = ""
    })
    else if (method === "runner.start") setState(function (s) {
      if (!s.webcamRunner) return
      if (params && params.replace) s.webcam = null
      s.webcamRunner.state = "running"
      s.webcamRunner.virtualDevice = "/dev/video2"
      s.webcamRunner.virtualLabel = "Flux Camera"
    })
    else if (method === "runner.stop") setState(function (s) {
      if (!s.webcamRunner) return
      s.webcamRunner.state = s.webcamRunner.clipPath ? "preview" : "idle"
      s.webcamRunner.virtualDevice = ""
      s.webcamRunner.virtualLabel = ""
    })
    else if (method === "mic.stop") setState(function (s) { s.mic = null })
    else if (method === "speaker.stop") setState(function (s) { s.speaker = null })
    else if (method === "screen.stop") setState(function (s) { s.screen = null })
    else if (method === "desktop.stop") setState(function (s) { s.desktop = null })
    else if (method === "browse.stop") setState(function (s) { s.browse = [] })
    else if (method === "settings.set") setState(function (s) { s.settings[params.key] = params.value })
    else if (method === "webcam.config") {
      var restarts = false
      setState(function (s) {
        if (!s.webcam) return
        if (params.reset) {
          s.webcam.config = JSON.parse(JSON.stringify(fixture.state.webcam.config))
          return
        }
        var c = params.config || {}
        for (var k in c) {
          if (["aspect", "resolution", "camera"].indexOf(k) >= 0 && s.webcam.config[k] !== c[k]) restarts = true
          s.webcam.config[k] = c[k]
        }
        // Like the phone, a new format or camera stops the stream for a moment.
        if (restarts) s.webcam.active = false
      })
      if (restarts) restartTimer.restart()
    }
    else if (method === "commands.add") {
      var id = "c" + Date.now()
      setState(function (s) { s.commands = (s.commands || []).concat([{ id: id, name: params.name, command: params.command }]) })
      result = { id: id }
    } else if (method === "commands.remove") {
      setState(function (s) { s.commands = (s.commands || []).filter(function (c) { return c.id !== params.id }) })
    }
    if (cb) Qt.callLater(function () { try { cb(null, result) } catch (e) {} })
  }

  property Timer restartTimer: Timer {
    interval: 1200
    onTriggered: root.setState(function (s) { if (s.webcam) s.webcam.active = true })
  }

  // The file chooser returns 2 sample paths.
  function pickFiles(title, cb) {
    calls.push("pickFiles")
    Qt.callLater(function () { try { cb(["/home/user/Pictures/kanagawa.png", "/home/user/notes.md"]) } catch (e) {} })
  }

  // The clipboard image check writes a sample path. A test that sets
  // failures.pasteFile gets null instead. The callback runs at once, so
  // the test sees the share.files request within the test function.
  function pasteFile(cb) {
    calls.push("pasteFile")
    var ok = !Object.prototype.hasOwnProperty.call(failures, "pasteFile")
    try { cb(ok ? "/run/user/1000/flux/paste-1.png" : null) } catch (e) {}
  }

  // The mock clipboard holds an image unless a test turns it off.
  property bool clipboardHasImage: true

  function hasClipboardImage() {
    calls.push("hasClipboardImage")
    return clipboardHasImage
  }

  function startDaemon(cb) {
    calls.push("startDaemon")
    connected = true
    Qt.callLater(function () { try { cb(true, "") } catch (e) {} })
  }

  Component.onCompleted: {
    var x = new XMLHttpRequest()
    x.open("GET", Qt.resolvedUrl("fixture.json"), false)
    x.send()
    if (!x.responseText) {
      console.warn("MockBackend: cannot read fixture.json. Set QML_XHR_ALLOW_FILE_READ=1.")
      return
    }
    fixture = JSON.parse(x.responseText)
    state = fixTimes(fixture.state)
    ready = true
  }
}
