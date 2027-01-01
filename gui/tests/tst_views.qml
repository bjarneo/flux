import QtQuick
import QtTest
import "../qml"
import "../qml/components"
import "../qml/tools"

// Checks of the shared views with the mock backend. To run them from the
// repository root:
//   make test-gui
Item {
  id: top
  width: 1180
  height: 760

  readonly property string pixel: "3f8e2a1c9b7d4e6fa0c5b8d2e1f47a93"
  readonly property string other: "a0000000000000000000000000000006"
  readonly property string iphone: "b71c04e9d2a84f3e9c6a5d1b0e8f2c47"

  MockBackend { id: mock }

  Component {
    id: viewComponent
    FluxView { width: 1180; height: 760; backend: mock }
  }

  Component {
    id: keyedComponent
    KeyedModel {}
  }

  // The page item of the view, or null.
  function page(view) {
    return findLoader(view).item
  }

  function findLoader(item) {
    for (var i = 0; i < item.children.length; i++) {
      var c = item.children[i]
      if (c.hasOwnProperty("url") && c.hasOwnProperty("sourceComponent")) return c
      var r = findLoader(c)
      if (r) return r
    }
    return null
  }

  function findBy(item, prop, value) {
    if (!item) return null
    if (item[prop] === value) return item
    for (var i = 0; i < item.children.length; i++) {
      var r = findBy(item.children[i], prop, value)
      if (r) return r
    }
    return null
  }

  // The first visible item with item[prop] === value, or null. Each
  // message of a thread has a hidden "Sending…" line.
  function findVisibleBy(item, prop, value) {
    if (!item || !item.visible) return null
    if (item[prop] === value) return item
    for (var i = 0; i < item.children.length; i++) {
      var r = findVisibleBy(item.children[i], prop, value)
      if (r) return r
    }
    return null
  }

  function requestsOf(method) {
    return mock.requests.filter(function (r) { return r.method === method })
  }

  TestCase {
    name: "Fmt"

    function test_tablesIgnorePrototypeMembers() {
      var names = ["Constructor", "__proto__", "hasOwnProperty", "toString", "valueOf"]
      var tokens = ["ok", "warn", "alt", "accent", "err"]
      for (var i = 0; i < names.length; i++) {
        compare(Fmt.appIcon(names[i]), "bell", names[i])
        verify(tokens.indexOf(Fmt.appToken(names[i])) >= 0, names[i])
      }
      compare(Fmt.glyph("constructor"), "")
      compare(Fmt.appIcon("Signal"), "chat")
    }

    function test_linkify() {
      var c = "#abc"
      compare(Fmt.linkify("hello world", c), "hello world")
      compare(Fmt.linkify("<b>x</b> & y", c), "&lt;b&gt;x&lt;/b&gt; &amp; y")
      compare(Fmt.linkify("a\nb", c), "a<br>b")
      compare(Fmt.linkify("see https://x.com/a.", c),
        'see <a href="https://x.com/a" style="color:#abc">https://x.com/a</a>.')
      compare(Fmt.linkify("<https://x.com>", c),
        '&lt;<a href="https://x.com" style="color:#abc">https://x.com</a>&gt;')
      compare(Fmt.linkify("http://x.com?a=1&b=2\nnext", c),
        '<a href="http://x.com?a=1&amp;b=2" style="color:#abc">http://x.com?a=1&amp;b=2</a><br>next')
      var bad = Fmt.linkify('https://e.com"style="font-size:99px"onx="', c)
      compare(bad, '<a href="https://e.com" style="color:#abc">https://e.com</a>&quot;style=&quot;font-size:99px&quot;onx=&quot;')
      verify(bad.indexOf('"font-size') < 0)
    }

    function test_urlToPath() {
      compare(Fmt.urlToPath("file:///home/u/a%20b.txt"), "/home/u/a b.txt")
      compare(Fmt.urlToPath("file://localhost/home/u/notes"), "/home/u/notes")
      compare(Fmt.urlToPath("file:/home/u/x"), "/home/u/x")
      compare(Fmt.urlToPath("trash:///notes.txt"), "")
      compare(Fmt.urlToPath("file://server/share/notes.txt"), "")
      compare(Fmt.urlToPath("sftp://host/home/u/notes.txt"), "")
      compare(Fmt.urlToPath("notes.txt"), "")
      compare(Fmt.urlToPath("file:///home/u/%E0%A4%A"), "")
      compare(Fmt.urlToPath("file:///home/u/a%00b"), "")
    }

    function test_webLink() {
      compare(Fmt.webLink(" https://omarchy.org/flux?x=1#top "), "https://omarchy.org/flux?x=1#top")
      compare(Fmt.webLink("HTTP://Example.com"), "HTTP://Example.com")
      compare(Fmt.webLink("http://user@192.168.1.5:8080/a"), "http://user@192.168.1.5:8080/a")
      compare(Fmt.webLink("http://[::1]:8080/"), "http://[::1]:8080/")
      compare(Fmt.webLink("omarchy.org/flux"), "https://omarchy.org/flux")
      compare(Fmt.webLink("www.example.com:8443?q=1"), "https://www.example.com:8443?q=1")
      var refused = ["file:///home/u/.ssh/id_ed25519", "ftp://example.com/a", "javascript://x%0aalert(1)",
        "https://", "http:///etc", "http://:8080/", "http://user@/", "/etc/passwd", "localhost",
        "mailto:a@example.com", "https://a b", "hello", "", null]
      for (var i = 0; i < refused.length; i++) compare(Fmt.webLink(refused[i]), "", String(refused[i]))
    }

    function test_hexGroups() {
      compare(Fmt.hexGroups("5EE6825F974ED59A"), "5EE6 825F 974E D59A")
      compare(Fmt.hexGroups("5bb22db11047f34b"), "5BB2 2DB1 1047 F34B")
      compare(Fmt.hexGroups("4F21A9C3"), "4F21 A9C3")
      compare(Fmt.hexGroups(""), "")
    }

    function test_showControls() {
      compare(Fmt.showControls("invoice\u202Efdp.exe"), "invoice[U+202E]fdp.exe")
      compare(Fmt.showControls("a\u2066b\u2069c\u200Fd\nE"), "a[U+2066]b[U+2069]c[U+200F]d[U+000A]E")
      compare(Fmt.showControls("photo 2026.jpg"), "photo 2026.jpg")
    }

    function test_nameKey() {
      compare(Fmt.nameKey(" Pixel  8 "), "pixel 8")
      compare(Fmt.nameKey("Pixel\u202E 8\u200B"), "pixel 8")
    }
  }

  TestCase {
    name: "Theme"

    // Stock Omarchy themes with low contrast: 2 light themes and a dark
    // theme.
    readonly property var themes: ({
      "rose-pine": 'background = "#faf4ed"\ndark_background = "#ede7e1"\nselection = "#dfdad9"\nforeground = "#575279"\naccent = "#56949f"\ngreen = "#286983"\nyellow = "#ea9d34"\nred = "#b4637a"\nmagenta = "#907aa9"\n',
      "catppuccin-latte": 'background = "#eff1f5"\ndark_background = "#e3e4e8"\nselection = "#ccd0da"\nforeground = "#4c4f69"\naccent = "#1e66f5"\ngreen = "#40a02b"\nyellow = "#df8e1d"\nred = "#d20f39"\nmagenta = "#ea76cb"\n',
      "miasma": 'background = "#222222"\ndark_background = "#191919"\nselection = "#383838"\nforeground = "#c2c2b0"\naccent = "#78824b"\ngreen = "#5f875f"\nyellow = "#b36d43"\nred = "#685742"\nmagenta = "#bb7744"\n'
    })

    function cleanup() {
      Theme.load("")
    }

    function atLeast(name, what, c, against, need) {
      var r = Theme.contrast(c, against)
      verify(r >= need, name + ": " + what + " " + c + " on " + against + " is " + r.toFixed(2) + ", needs " + need)
    }

    // Checks each role pair of the contrast rules in Theme.qml.
    function checkRules(name) {
      var T = Theme
      var i
      var surfaces = [T.bg, T.bg2]
      for (i = 0; i < 3; i++) atLeast(name, "fg", T.fg, [T.bg, T.bg2, T.bg3][i], 4.5)
      atLeast(name, "fg", T.fg, T.dim, 1.4)
      for (i = 0; i < 2; i++) atLeast(name, "dim", T.dim, surfaces[i], 4.5)
      atLeast(name, "dim", T.dim, T.bg3, 3)
      var fills = ["accent", "ok", "warn", "err", "alt"]
      for (var k = 0; k < fills.length; k++) {
        var c = T[fills[k]]
        for (i = 0; i < 2; i++) atLeast(name, fills[k], c, surfaces[i], 4.5)
        atLeast(name, fills[k], c, T.mix(T.bg2, c, 0.18), 3)
        atLeast(name, fills[k], c, T.mix(T.bg, c, 0.16), 3)
      }
      atLeast(name, "accent", T.accent, T.mix(T.bg2, T.accent, 0.18), 4.5)
      for (i = 0; i < 2; i++) atLeast(name, "edge", T.edge, surfaces[i], 3)
      // The fill of a sent entry in the chat, and its inks.
      var inks = ["fg", "accent", "ok", "warn", "err", "sentDim"]
      for (i = 0; i < inks.length; i++) atLeast(name, inks[i], T[inks[i]], T.sent, 4.5)
    }

    function test_defaultsMeetTheRules() {
      Theme.load("")
      checkRules("Tokyo Night")
      // A color that meets its needs stays as it is.
      verify(Qt.colorEqual(Theme.accent, "#7aa2f7"))
      verify(Qt.colorEqual(Theme.ok, "#9ece6a"))
      verify(Qt.colorEqual(Theme.bg3, "#292e42"))
      // A sent entry has a fill of its own.
      verify(!Qt.colorEqual(Theme.sent, Theme.bg2))
    }

    function test_lowContrastThemesMeetTheRules() {
      for (var name in themes) {
        Theme.load(themes[name])
        checkRules(name)
      }
    }

    function test_guardKeepsTheSurfacesAndPassingColors() {
      Theme.load(themes["miasma"])
      // The surfaces come from the theme without a change.
      verify(Qt.colorEqual(Theme.bg, "#222222"))
      verify(Qt.colorEqual(Theme.bg2, "#191919"))
      verify(Qt.colorEqual(Theme.bg3, "#383838"))
      // The foreground passes, so it stays.
      verify(Qt.colorEqual(Theme.fg, "#c2c2b0"))
      // The red of miasma fails, and the guard makes it lighter.
      verify(Theme.luminance(Theme.err) > Theme.luminance("#685742"))
      Theme.load(themes["rose-pine"])
      // In a light theme, the guard makes a color darker.
      verify(Theme.luminance(Theme.warn) < Theme.luminance("#ea9d34"))
    }
  }

  TestCase {
    name: "KeyedModel"

    function test_prototypeKeys() {
      var model = createTemporaryObject(keyedComponent, top)
      var list = [{ id: "__proto__", v: 1 }, { id: "hasOwnProperty", v: 2 }, { id: "constructor", v: 3 }, { id: "a", v: 4 }]
      model.values = list
      compare(model.count, 4)
      compare(model.byId["hasOwnProperty"].v, 2)
      compare(model.byId["__proto__"].v, 1)
      compare(model.byId["constructor"].v, 3)
      // New objects with the same keys keep the rows.
      var removed = 0
      var inserted = 0
      model.rowsRemoved.connect(function () { removed++ })
      model.rowsInserted.connect(function () { inserted++ })
      model.values = list.map(function (o) { return { id: o.id, v: o.v + 10 } })
      compare(removed, 0)
      compare(inserted, 0)
      compare(model.byId["hasOwnProperty"].v, 12)
    }

    function test_duplicateKeys() {
      var model = createTemporaryObject(keyedComponent, top)
      model.values = [{ id: "a" }, { id: "a#1" }, { id: "a" }]
      compare(model.count, 3)
      var keys = [model.get(0).key, model.get(1).key, model.get(2).key]
      compare(keys.filter(function (k, i) { return keys.indexOf(k) === i }).length, 3)
    }

    function test_scopeRebuildsRows() {
      var model = createTemporaryObject(keyedComponent, top)
      model.values = [{ id: "n1" }, { id: "n2" }]
      var removed = 0
      model.rowsRemoved.connect(function () { removed++ })
      model.scope = "other device"
      verify(removed > 0)
      compare(model.count, 2)
    }
  }

  TestCase {
    name: "Messages"
    when: mock.ready

    function init() {
      mock.state = mock.fixTimes(mock.fixture.state)
      mock.failures = {}
      mock.requests = []
    }

    function test_deviceSwitchResetsThread() {
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      view.tab = "messages"
      tryVerify(function () { return !!page(view) && !!page(view).selected })
      var p = page(view)
      p.open(p.convos.filter(function (c) { return c.thread === 1 })[0])
      tryCompare(p, "loaded", true)
      verify(p.messages.length > 0)

      mock.setState(function (s) {
        s.devices.push({ id: top.other, name: "Pixel 7a", type: "phone", paired: true, online: true, pairState: "paired", plugins: ["sms"], notifications: [], conversations: [
          { thread: 7, name: "Kari", address: "+4790011223", addresses: ["+4790011223"], last: "See you", time: 1 }
        ] })
      })
      view.selectedId = top.other
      compare(p.devId, top.other)
      // The thread of the first phone is gone at once, and the first
      // conversation of the new phone loads.
      verify(!p.selected || p.selectedDev === top.other)
      compare(p.outbox.length, 0)
      tryVerify(function () { return !!p.selected && p.selected.thread === 7 })
      compare(p.selectedDev, top.other)

      findBy(p, "placeholder", "Text message via Pixel 7a").text = "On my way"
      p.send()
      var sent = requestsOf("sms.send")
      compare(sent.length, 1)
      compare(sent[0].params.device, top.other)
      compare(sent[0].params.addresses, ["+4790011223"])
    }

    // fluxd keeps the outbox, so a sent message keeps its state when the
    // user opens another tab and comes back.
    function test_outboxStaysAfterTabChange() {
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      view.tab = "messages"
      tryVerify(function () { return !!page(view) && page(view).loaded })
      var p = page(view)
      compare(p.selected.thread, 1)
      findBy(p, "placeholder", "Text message via Pixel 8").text = "On my way"
      p.send()
      var sent = requestsOf("sms.send")
      compare(sent.length, 1)
      compare(sent[0].params.addresses, ["+4791234567"])
      tryVerify(function () { return !!findVisibleBy(p, "text", "Sending…") })
      compare(p.outbox.length, 1)
      compare(p.outbox[0].thread, 1)

      // The phone does not report the message, and fluxd marks it as failed.
      mock.updateDevice(top.pixel, function (d) {
        d.outbox[0].pending = false
        d.outbox[0].failed = true
        return d
      })
      view.tab = "notifications"
      tryVerify(function () { return !!page(view) && page(view) !== p })
      view.tab = "messages"
      tryVerify(function () { return !!page(view) && page(view).loaded && page(view).selected.thread === 1 })
      p = page(view)
      tryVerify(function () { return !!findVisibleBy(p, "text", "Not sent") })
      compare(p.shown[p.shown.length - 1].body, "On my way")

      // A state event that changes no entry keeps the list of the page.
      var before = p.outbox
      mock.updateDevice(top.pixel, function (d) {
        d.battery = { charge: 12, charging: false }
        return d
      })
      verify(p.outbox === before)

      // The phone reports the message, and fluxd removes the entry.
      mock.updateDevice(top.pixel, function (d) {
        d.outbox = []
        return d
      })
      compare(p.outbox.length, 0)
      tryVerify(function () { return !findVisibleBy(p, "text", "Not sent") })
    }

    // A failed entry shows at its time among the messages. A pending entry
    // stays at the end.
    function test_outboxInTimeOrder() {
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      view.tab = "messages"
      tryVerify(function () { return !!page(view) && page(view).loaded })
      var p = page(view)
      compare(p.selected.thread, 1)
      var now = Math.floor(Date.now() / 1000)
      mock.updateDevice(top.pixel, function (d) {
        d.outbox = [
          { thread: 1, address: "+4791234567", body: "Not yet", time: now - 240, outgoing: true, pending: false, failed: true },
          { thread: 1, address: "+4791234567", body: "Still sending", time: now - 600, outgoing: true, pending: true, failed: false },
        ]
        return d
      })
      compare(p.shown.map(function (m) { return m.body }), ["Hi honey!", "Not yet", "Dinner sunday? bring the kids", "Still sending"])
    }

    // A message that the phone reports loads the open thread again, also
    // when the message is older than the last message.
    function test_reportedChangeLoadsThread() {
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      view.tab = "messages"
      tryVerify(function () { return !!page(view) && page(view).loaded })
      var p = page(view)
      compare(p.selected.thread, 1)
      var loads = requestsOf("sms.thread").length
      mock.updateDevice(top.pixel, function (d) {
        d.conversations[0].changes = 1
        return d
      })
      compare(requestsOf("sms.thread").length, loads + 1)
      compare(requestsOf("sms.thread")[loads].params.thread, 1)
    }

    function test_sendRefusesThreadOfOtherDevice() {
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      view.tab = "messages"
      tryVerify(function () { return !!page(view) && !!page(view).selected })
      var p = page(view)
      findBy(p, "placeholder", "Text message via Pixel 8").text = "Hello"
      // A thread that the page holds for another device.
      p.selectedDev = "b71c04e9d2a84f3e9c6a5d1b0e8f2c47"
      p.send()
      compare(requestsOf("sms.send").length, 0)
    }

    function test_loadErrorShowsRetry() {
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      view.tab = "messages"
      tryVerify(function () { return !!page(view) && page(view).loaded })
      var p = page(view)
      mock.failures = { "sms.thread": { code: "timeout", message: "Pixel 8 did not send the conversation" } }
      p.open(p.convos.filter(function (c) { return c.thread === 2 })[0])
      // The messages of the earlier thread do not show under the new name.
      compare(p.messages.length, 0)
      tryCompare(p, "loading", false)
      compare(p.loadError, "Pixel 8 did not send the conversation")
      var retry = findBy(p, "text", "Retry")
      verify(!!retry && retry.visible)

      mock.failures = {}
      retry.clicked()
      tryCompare(p, "loaded", true)
      compare(p.loadError, "")

      // Thread 2 opens again before thread 3 answers, and its load fails.
      mock.failures = { "sms.thread": { code: "timeout", message: "slow phone" } }
      var two = p.selected
      p.open(p.convos.filter(function (c) { return c.thread === 3 })[0])
      p.open(two)
      compare(p.messages.length, 0)
      verify(p.loading)
      verify(!p.loaded)
      tryCompare(p, "loading", false)
      compare(p.selected.thread, 2)
      compare(p.loadError, "slow phone")
      verify(!p.loaded)
      retry = findBy(p, "text", "Retry")
      verify(!!retry && retry.visible)
      mock.failures = {}
    }
  }

  TestCase {
    name: "PairRequests"
    when: mock.ready

    function init() {
      mock.state = mock.fixTimes(mock.fixture.state)
      mock.requests = []
    }

    function request(id, key) {
      mock.setState(function (s) {
        s.devices = s.devices.filter(function (d) { return d.id !== id })
        s.devices.push({ id: id, name: "work-thinkpad", type: "laptop", ip: "192.168.1.70", paired: false, online: true, pairState: "incoming", pairKey: key, plugins: [], notifications: [], conversations: [] })
      })
    }

    function test_drawerOpensOncePerRequest() {
      var view = createTemporaryObject(viewComponent, top)
      view.width = 600
      tryVerify(function () { return view.allDevices.length > 0 })
      request("c0ffee0000000000000000000000beef", "9B03E7D16A2FC048")
      verify(view.drawerOpen)
      view.drawerOpen = false
      // The same request again, with a new key, and an unrelated event.
      request("c0ffee0000000000000000000000beef", "1111222233334444")
      mock.updateDevice(top.pixel, function (d) { d.battery = { charge: 10, charging: false }; return d })
      verify(!view.drawerOpen)
      // A new request opens the drawer again. The card keeps the first.
      request("c0ffee0000000000000000000000cafe", "5555666677778888")
      verify(view.drawerOpen)
      compare(view.pairRequest.id, "c0ffee0000000000000000000000beef")
      view.drawerOpen = false
      // Both devices withdraw, and 1 of them asks again.
      withdraw("c0ffee0000000000000000000000beef")
      withdraw("c0ffee0000000000000000000000cafe")
      request("c0ffee0000000000000000000000beef", "9999AAAABBBBCCCC")
      verify(!view.drawerOpen)
      // After 5 minutes, the request counts as new again.
      withdraw("c0ffee0000000000000000000000beef")
      var shown = view.requestShown
      shown["c0ffee0000000000000000000000beef"].until = Date.now() - view.requestQuiet - 1000
      view.requestShown = shown
      request("c0ffee0000000000000000000000beef", "DDDDEEEEFFFF0000")
      verify(view.drawerOpen)
    }

    function withdraw(id) {
      mock.setState(function (s) { s.devices = s.devices.filter(function (d) { return d.id !== id }) })
    }

    // The desktop started the pairing, and the device accepted. The card
    // offers Confirm with the delay of Accept, and each answer names the
    // key of the pairing.
    function test_confirmCard() {
      var view = createTemporaryObject(viewComponent, top)
      tryVerify(function () { return view.allDevices.length > 0 })
      var confirm = mock.fixture.pairing.confirm
      mock.updateDevice(confirm.id, function () { return JSON.parse(JSON.stringify(confirm)) })
      compare(view.pairRequest.id, confirm.id)
      verify(!view.discoveredRows.some(function (d) { return d.id === confirm.id }))
      var card = findBy(view, "armKey", confirm.id + ":" + confirm.pairKey)
      verify(!!card && card.visible && card.confirm)
      verify(!!findBy(card, "text", "Confirm the pairing with OnePlus 12"))
      var button = findBy(card, "text", "Confirm")
      verify(!!button)
      verify(!card.armed)
      tryCompare(card, "armed", true, 3000)
      button.clicked()
      var accepts = requestsOf("pair.accept")
      compare(accepts.length, 1)
      compare(accepts[0].params.device, confirm.id)
      compare(accepts[0].params.key, confirm.pairKey)
      card.reject()
      compare(requestsOf("pair.reject")[0].params.key, confirm.pairKey)
    }

    function test_acceptArmsAfterDelay() {
      var view = createTemporaryObject(viewComponent, top)
      tryVerify(function () { return view.allDevices.length > 0 })
      request("c0ffee0000000000000000000000beef", "9B03E7D16A2FC048")
      var card = findBy(view, "armKey", "c0ffee0000000000000000000000beef:9B03E7D16A2FC048")
      verify(!!card)
      verify(!card.armed)
      tryCompare(card, "armed", true, 3000)
      // A new key starts the wait again.
      request("c0ffee0000000000000000000000beef", "1111222233334444")
      verify(!card.armed)
      tryCompare(card, "armed", true, 3000)
      // A resend without the address hides a line, which moves Accept.
      mock.setState(function (s) {
        s.devices.forEach(function (d) { if (d.id === "c0ffee0000000000000000000000beef") d.ip = "" })
      })
      // The column lays out its lines before the next frame.
      tryVerify(function () { return !card.armed }, 500)
      tryCompare(card, "armed", true, 3000)
    }

    // A connect by address asks the device that answered to pair. A failed
    // connect asks nothing and frees the field.
    function test_pairByAddress() {
      var view = createTemporaryObject(viewComponent, top)
      tryVerify(function () { return view.allDevices.length > 0 })
      view.startPair()
      view.pairAddress("  192.168.1.20 ")
      compare(requestsOf("pair.address")[0].params.address, "192.168.1.20")
      tryVerify(function () { return requestsOf("pair.request").length === 1 })
      compare(requestsOf("pair.request")[0].params.device, "c0ffee00000000000000000000000add")
      verify(!view.addressBusy)
      mock.failures = { "pair.address": { code: "unreachable", message: "cannot reach 10.0.0.9" } }
      view.pairAddress("10.0.0.9")
      tryVerify(function () { return !view.addressBusy })
      compare(requestsOf("pair.request").length, 1)
      mock.failures = {}
    }

    function test_discoveredTwinIsMarked() {
      var view = createTemporaryObject(viewComponent, top)
      tryVerify(function () { return view.allDevices.length > 0 })
      mock.setState(function (s) {
        s.devices.push({ id: "a0000000000000000000000000000005", name: "pixel  8", type: "phone", ip: "192.168.1.66", fingerprint: "E7A10C5F2B98D364", paired: false, online: true, pairState: "none", plugins: [], notifications: [], conversations: [] })
      })
      var row = view.discoveredRows.find(function (d) { return d.id === "a0000000000000000000000000000005" })
      compare(row.twin, "Same name as a paired device")
      compare(row.fingerprint, "E7A10C5F2B98D364")
      var oneplus = view.discoveredRows.find(function (d) { return d.name === "OnePlus 12" })
      compare(oneplus.twin, "")
    }
  }

  TestCase {
    name: "PhoneText"
    when: mock.ready

    function init() {
      mock.state = mock.fixTimes(mock.fixture.state)
      mock.requests = []
    }

    // The tooltip of a rail button, found by its text.
    function findTip(obj, text) {
      if (!obj) return null
      if (obj.delay === 400 && obj.text === text && obj.contentItem !== undefined) return obj
      var kids = obj.data || []
      for (var i = 0; i < kids.length; i++) {
        var r = findTip(kids[i], text)
        if (r) return r
      }
      return null
    }

    function test_railTooltipIsPlainText() {
      mock.updateDevice(top.pixel, function (d) { d.name = "<b>Pixel</b>"; return d })
      var view = createTemporaryObject(viewComponent, top)
      view.width = 800
      var tip = null
      tryVerify(function () { tip = findTip(view, "<b>Pixel</b> · connected"); return !!tip })
      compare(tip.contentItem.textFormat, Text.PlainText)
    }

    function test_notificationWithPrototypeId() {
      mock.updateDevice(top.pixel, function (d) {
        d.notifications = [{ id: "hasOwnProperty", app: "Constructor", title: "Hello", text: "", time: 1, dismissable: true, actions: [] }]
        return d
      })
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      view.tab = "notifications"
      tryVerify(function () { return !!page(view) && !!findBy(page(view), "text", "Hello") })
      var close = findBy(page(view), "tip", "Dismiss on the phone")
      verify(!!close)
      close.clicked()
      var sent = requestsOf("notification.dismiss")
      compare(sent.length, 1)
      compare(sent[0].params.id, "hasOwnProperty")
    }
  }

  TestCase {
    name: "Errors"
    when: mock.ready

    function init() {
      mock.state = mock.fixTimes(mock.fixture.state)
      mock.failures = {}
      mock.requests = []
    }

    function cleanup() {
      mock.failures = {}
    }

    function test_smsSendErrorShowsAtField() {
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      view.tab = "messages"
      tryVerify(function () { return !!page(view) && page(view).loaded })
      var p = page(view)
      var msg = "The message has 1700 characters. Send at most 1600"
      mock.failures = { "sms.send": { code: "bad_params", message: msg } }
      var draft = findBy(p, "placeholder", "Text message via Pixel 8")
      draft.text = "A long message"
      p.send()
      tryCompare(p, "sendError", msg)
      var line = findBy(p, "text", msg)
      verify(!!line && line.visible)
      // The draft stays for a change, and nothing shows as sent.
      compare(draft.text, "A long message")
      compare(p.outbox.length, 0)
      draft.text = "A short message"
      compare(p.sendError, "")
      verify(!line.visible)
    }

    function test_smsSendErrorInOtherThreadShowsInToast() {
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      view.tab = "messages"
      tryVerify(function () { return !!page(view) && page(view).loaded })
      var p = page(view)
      var msg = "The message has 1700 characters. Send at most 1600"
      mock.failures = { "sms.send": { code: "bad_params", message: msg } }
      findBy(p, "placeholder", "Text message via Pixel 8").text = "A long message"
      var sent = p.selected.thread
      p.send()
      // The user opens a different thread before fluxd answers.
      p.open(p.convos.filter(function (c) { return c.thread !== sent })[0])
      tryVerify(function () { var t = findBy(view, "message", msg); return !!t && t.visible })
      compare(p.sendError, "")
    }

    function test_smsSendErrorAfterPageShowsInToast() {
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      view.tab = "messages"
      tryVerify(function () { return !!page(view) && page(view).loaded })
      var p = page(view)
      var msg = "The message has 1700 characters. Send at most 1600"
      mock.failures = { "sms.send": { code: "bad_params", message: msg } }
      findBy(p, "placeholder", "Text message via Pixel 8").text = "A long message"
      p.send()
      // The user opens a different tab before fluxd answers.
      view.tab = "notifications"
      tryVerify(function () { var t = findBy(view, "message", msg); return !!t && t.visible })
    }

    function test_clipboardErrorShowsInToast() {
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      tryVerify(function () { return view.devOnline })
      var msg = "The text has 1048577 bytes. Flux shares at most 1 MiB of text"
      mock.failures = { "clipboard.send": { code: "too_large", message: msg } }
      view.sendClipboard()
      compare(requestsOf("clipboard.send").length, 1)
      tryVerify(function () { var t = findBy(view, "message", msg); return !!t && t.visible })
    }

    function test_clipboardDeleteCallsApi() {
      var view = createTemporaryObject(viewComponent, top)
      view.tab = "chat"
      tryVerify(function () { return (mock.state.clipboard || []).length > 0 })
      var id = mock.state.clipboard[0].id
      view.call("clipboard.delete", { id: id })
      tryVerify(function () { return (mock.state.clipboard || []).filter(function (e) { return e.id === id }).length === 0 })
    }

    function test_clipboardClearCallsApi() {
      var view = createTemporaryObject(viewComponent, top)
      view.tab = "chat"
      tryVerify(function () { return (mock.state.clipboard || []).length > 0 })
      view.call("clipboard.clear", {})
      tryVerify(function () { return (mock.state.clipboard || []).filter(function (e) { return !e.pinned }).length === 0 })
    }

    function test_clipboardLimitSetting() {
      var view = createTemporaryObject(viewComponent, top)
      view.tab = "chat"
      view.call("settings.set", { key: "clipboardLimit", value: 25 })
      tryCompare(mock.state.settings, "clipboardLimit", 25)
    }
  }

  TestCase {
    name: "Limits"
    when: mock.ready

    function init() {
      mock.state = mock.fixTimes(mock.fixture.state)
      mock.requests = []
    }

    function test_notificationShowsAtMost8Actions() {
      var actions = []
      for (var i = 0; i < 12; i++) actions.push("Action " + i)
      mock.updateDevice(top.pixel, function (d) {
        d.notifications = [
          { id: "many", app: "Mail", title: "Many actions", text: "", time: 1, dismissable: true, actions: actions },
          { id: "number", app: "Mail", title: "Number actions", text: "", time: 1, dismissable: true, actions: 1000 }
        ]
        return d
      })
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      view.tab = "notifications"
      tryVerify(function () { return !!page(view) && !!findBy(page(view), "text", "Many actions") })
      verify(!!findBy(page(view), "text", "Action 7"))
      verify(!findBy(page(view), "text", "Action 8"))
      compare(findBy(page(view), "actionsText", JSON.stringify(actions.slice(0, 8))).actions.length, 8)
      // Actions that are not a list give no buttons.
      var card = findBy(page(view), "text", "Number actions")
      while (card && !card.hasOwnProperty("actionsText")) card = card.parent
      verify(!!card)
      compare(card.actionsText, "[]")
      compare(card.actions.length, 0)
    }

    function test_cameraShowsAtMost16Chips() {
      mock.setState(function (s) {
        var aspects = []
        var resolutions = []
        for (var i = 0; i < 40; i++) {
          aspects.push(i + ":1")
          resolutions.push(100 + i)
        }
        s.webcam.caps.aspects = aspects
        s.webcam.caps.resolutions = resolutions
        s.webcam.caps.cameras = 100000
        s.webcam.caps.whiteBalance = "auto"
      })
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      view.tab = "device"
      var card = null
      tryVerify(function () { card = findBy(page(view), "objectName", "cameraCard"); return !!card })
      compare(card.aspects.length, 16)
      compare(card.resolutions.length, 16)
      compare(card.cameras.length, 0)
      compare(card.whiteBalances.length, 0)
      // An empty list gives the default formats.
      mock.setState(function (s) { s.webcam.caps.aspects = [] })
      compare(card.aspects, ["16:9", "4:3", "1:1", "9:16"])
    }

    function test_devicePageShowsBrowseSessions() {
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      view.tab = "device"
      var card = null
      tryVerify(function () { card = findBy(page(view), "objectName", "browseCard"); return !!card })
      verify(!card.visible)
      mock.setState(function (s) { s.browse = [{ device: top.pixel, name: "Pixel 8", since: 1790000000 }] })
      verify(card.visible)
      compare(card.title, "Pixel 8 browses this computer")
      card.stop()
      compare(requestsOf("browse.stop").length, 1)
      verify(!card.visible)
    }

    function test_devicePageShowsFingerprint() {
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      view.tab = "device"
      var line = null
      tryVerify(function () { line = findBy(page(view), "objectName", "fingerprint"); return !!line })
      verify(line.visible)
      verify(!!findBy(line, "text", "5EE6 825F 974E D59A"))
      mock.updateDevice(top.pixel, function (d) { d.fingerprint = ""; return d })
      verify(!line.visible)
    }
  }

  TestCase {
    name: "StreamStart"
    when: mock.ready

    function init() {
      mock.state = mock.fixTimes(mock.fixture.state)
      mock.requests = []
      mock.failures = {}
      mock.setState(function (s) { s.webcam = null; s.mic = null })
    }

    function cleanup() {
      mock.failures = {}
    }

    function canAsk(on) {
      mock.updateDevice(top.pixel, function (d) {
        d.plugins = d.plugins.filter(function (p) { return p !== "streamrequest" })
        if (on) d.plugins.push("streamrequest")
        return d
      })
    }

    function cards(view) {
      var camera = null
      var mic = null
      tryVerify(function () {
        camera = findBy(page(view), "objectName", "cameraCard")
        mic = findBy(page(view), "objectName", "micCard")
        return !!camera && !!mic
      })
      return { camera: camera, mic: mic }
    }

    function overview() {
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      view.tab = "device"
      return view
    }

    // A device that does not list streamrequest gets no Start, and the
    // cards stay hidden without a stream.
    function test_noStartWithoutTheFeature() {
      var c = cards(overview())
      verify(!c.camera.visible)
      verify(!c.mic.visible)
      canAsk(true)
      verify(c.camera.visible)
      verify(c.mic.visible)
      mock.updateDevice(top.pixel, function (d) { d.online = false; return d })
      verify(!c.camera.visible)
      verify(!c.mic.visible)
    }

    function test_startAsksTheDevice() {
      canAsk(true)
      var view = overview()
      var c = cards(view)
      var start = findBy(c.camera, "objectName", "startButton")
      verify(c.camera.idle)
      verify(start.visible)
      compare(c.camera.idleTitle, "The webcam is off")
      start.clicked()
      compare(requestsOf("webcam.start").length, 1)
      compare(requestsOf("webcam.start")[0].params.device, top.pixel)
      tryCompare(c.camera, "note", "Confirm on Pixel 8.")
      compare(c.camera.idleTitle, "Asked Pixel 8 to start the webcam")
      tryVerify(function () { var t = findBy(view, "message", "Asked Pixel 8 to start the webcam. Confirm on Pixel 8."); return !!t && t.visible })

      // The stream starts on the phone after the tap. The card then has no
      // Start button and no note.
      mock.setState(function (s) { s.webcam = JSON.parse(JSON.stringify(mock.fixture.state.webcam)) })
      verify(!start.visible)
      compare(c.camera.note, "")

      var micStart = findBy(c.mic, "objectName", "startButton")
      verify(micStart.visible)
      c.mic.start()
      compare(requestsOf("mic.start").length, 1)
      compare(requestsOf("mic.start")[0].params.device, top.pixel)
      tryCompare(c.mic, "note", "Confirm on Pixel 8.")
      compare(c.mic.idleTitle, "Asked Pixel 8 to start the mic")
      mock.setState(function (s) { s.mic = JSON.parse(JSON.stringify(mock.fixture.state.mic)) })
      verify(!micStart.visible)
    }

    // A stream that failed ended, so Start shows next to the error.
    function test_startAfterAnError() {
      canAsk(true)
      var c = cards(overview())
      mock.setState(function (s) { s.mic = { error: "pw-cat is not installed", source: "Flux Microphone" } })
      verify(c.mic.failed)
      verify(findBy(c.mic, "objectName", "startButton").visible)
      mock.setState(function (s) { s.webcam = { error: "The v4l2loopback module is not loaded", label: "Flux Camera" } })
      verify(c.camera.failed)
      verify(findBy(c.camera, "objectName", "startButton").visible)
    }

    // An error of fluxd shows in a toast, and the card does not wait.
    function test_startErrorShowsInToast() {
      canAsk(true)
      var view = overview()
      var c = cards(view)
      var msg = "Pixel 8 got a request for the mic less than 3 seconds ago. Wait, then ask again"
      mock.failures = { "mic.start": { code: "too_soon", message: msg } }
      c.mic.start()
      tryVerify(function () { var t = findBy(view, "message", msg); return !!t && t.visible })
      compare(c.mic.note, "")
      // fluxd sent no request, so Start is active again at once.
      verify(findBy(c.mic, "objectName", "startButton").active)
    }

    // A start that fails at once comes only as an error state. The error
    // then removes the note. A change of other state keeps it.
    function test_failureRemovesTheNote() {
      canAsk(true)
      var c = cards(overview())
      c.camera.start()
      tryCompare(c.camera, "note", "Confirm on Pixel 8.")
      mock.updateDevice(top.pixel, function (d) { d.battery.charge = 12; return d })
      compare(c.camera.note, "Confirm on Pixel 8.")
      mock.setState(function (s) { s.webcam = { error: "ffmpeg is not installed on the computer", label: "Flux Camera" } })
      verify(c.camera.failed)
      compare(c.camera.note, "")
      compare(c.camera.idleTitle, "The webcam is off")

      c.mic.start()
      tryCompare(c.mic, "note", "Confirm on Pixel 8.")
      mock.setState(function (s) { s.mic = { error: "pw-cat is not installed", source: "Flux Microphone" } })
      verify(c.mic.failed)
      compare(c.mic.note, "")
    }

    // A request next to an old error keeps the note while the state stays
    // the same. A stream that starts removes the note.
    function test_noteNextToAnError() {
      canAsk(true)
      var c = cards(overview())
      mock.setState(function (s) { s.webcam = { error: "The v4l2loopback module is not loaded", label: "Flux Camera" } })
      c.camera.start()
      tryCompare(c.camera, "note", "Confirm on Pixel 8.")
      mock.setState(function (s) { s.webcam = { error: "The v4l2loopback module is not loaded", label: "Flux Camera" } })
      compare(c.camera.note, "Confirm on Pixel 8.")
      mock.setState(function (s) { s.webcam = JSON.parse(JSON.stringify(mock.fixture.state.webcam)) })
      compare(c.camera.note, "")
    }

    // fluxd refuses a second request of the kind to the device in 3
    // seconds. A double click therefore sends 1 request, and Start is
    // inactive until the 3 seconds end.
    function test_doubleClickSendsOneRequest() {
      canAsk(true)
      var view = overview()
      var c = cards(view)
      var start = findBy(c.camera, "objectName", "startButton")
      verify(start.active)
      // The window must show before it gets mouse events.
      tryVerify(function () { return windowShown })
      waitForRendering(view)
      mouseDoubleClickSequence(start)
      tryCompare(c.camera, "note", "Confirm on Pixel 8.")
      compare(requestsOf("webcam.start").length, 1)
      verify(!start.active)
      c.camera.start()
      compare(requestsOf("webcam.start").length, 1)
      tryVerify(function () { return start.active }, 4000)
      start.clicked()
      compare(requestsOf("webcam.start").length, 2)
    }

    // The phone speaker card shows Start only for a device that lists
    // speaker, asks the device, and shows the stream with its muted output.
    function test_speakerCard() {
      canAsk(true)
      var view = overview()
      var card = null
      tryVerify(function () { card = findBy(page(view), "objectName", "speakerCard"); return !!card })
      verify(!card.visible)
      mock.updateDevice(top.pixel, function (d) { d.plugins.push("speaker"); return d })
      verify(card.visible)
      compare(card.idleTitle, "The phone speaker is off")
      var start = findBy(card, "objectName", "startButton")
      verify(start.visible)
      start.clicked()
      compare(requestsOf("speaker.start").length, 1)
      compare(requestsOf("speaker.start")[0].params.device, top.pixel)
      tryCompare(card, "note", "Confirm on Pixel 8.")
      compare(card.idleTitle, "Asked Pixel 8 to play the audio of this computer")
      tryVerify(function () { var t = findBy(view, "message", "Asked Pixel 8 to play the audio of this computer. Confirm on Pixel 8."); return !!t && t.visible })

      mock.setState(function (s) { s.speaker = { active: true, to: top.pixel, toName: "Pixel 8", rate: 48000, channels: 2, mute: true, muted: "Laptop Speakers" } })
      verify(card.live)
      verify(!start.visible)
      compare(card.note, "")
      compare(card.title, "Pixel 8 plays the audio of this computer")
      compare(card.detail, "Laptop Speakers is muted")
      mock.setState(function (s) { s.speaker.muted = "" })
      compare(card.detail, "48 kHz · stereo")
      card.stop()
      compare(requestsOf("speaker.stop").length, 1)
      verify(!card.live)

      // A stream to another device shows on the page of that device.
      mock.setState(function (s) { s.speaker = { active: true, to: "another", toName: "Other" } })
      verify(card.idle)
    }
  }

  TestCase {
    name: "Chat"
    when: mock.ready

    function init() {
      mock.state = mock.fixTimes(mock.fixture.state)
      mock.requests = []
      mock.failures = {}
    }

    function cleanup() {
      mock.failures = {}
    }

    function chat(id) {
      var view = createTemporaryObject(viewComponent, top)
      tryVerify(function () { return view.allDevices.length > 0 })
      view.selectedId = id || top.pixel
      view.tab = "chat"
      tryVerify(function () { return !!page(view) && page(view).hasOwnProperty("items") })
      return view
    }

    function keys(view) {
      return page(view).items.map(function (e) { return e.key }).sort()
    }

    function draft(view) {
      return findBy(page(view), "objectName", "chatDraft")
    }

    // A thread holds what the device sent, what this computer sent to it,
    // and the local copies that clipboard sync sent to it.
    function test_threadOfTheDevice() {
      var view = chat()
      // A key is "c" and the ID of a clip, or "t" and the ID of a file.
      compare(keys(view), ["cc1", "cc2", "cc4", "cc5", "cc6", "cc7", "cc8", "tt1", "tt2", "tt3", "tt4", "tt5"])
      view.selectedId = top.iphone
      compare(keys(view), ["cc3", "cc4"])
      // Newest first, so the newest entry is at the bottom of the list.
      var items = page(view).items
      verify(items[0].at >= items[1].at)
    }

    function test_textGoesToTheClipboardOfTheDevice() {
      var view = chat()
      var field = draft(view)
      field.text = "Gate B14\n"
      page(view).send()
      var sent = requestsOf("clipboard.send")
      compare(sent.length, 1)
      compare(sent[0].params.device, top.pixel)
      compare(sent[0].params.text, "Gate B14")
      compare(requestsOf("share.url").length, 0)
      tryCompare(field, "text", "")
    }

    function test_linkOpensOnTheDevice() {
      var view = chat()
      draft(view).text = "omarchy.org/flux"
      page(view).send()
      var sent = requestsOf("share.url")
      compare(sent.length, 1)
      compare(sent[0].params.device, top.pixel)
      compare(sent[0].params.url, "https://omarchy.org/flux")
      compare(requestsOf("clipboard.send").length, 0)
    }

    // An error shows above the dock, and the draft stays.
    function test_sendErrorKeepsTheDraft() {
      var view = chat()
      var msg = "Clipboard access is off for this device"
      mock.failures = { "clipboard.send": { code: "disabled", message: msg } }
      var field = draft(view)
      field.text = "Gate B14"
      page(view).send()
      var line = findBy(page(view), "objectName", "chatError")
      tryVerify(function () { return line.visible && line.text === msg })
      compare(field.text, "Gate B14")
      // A new draft clears the error.
      field.text = "Gate B15"
      verify(!line.visible)
    }

    function test_offlineDeviceSendsNoText() {
      mock.updateDevice(top.pixel, function (d) { d.online = false; return d })
      var view = chat()
      draft(view).text = "Gate B14"
      verify(!findBy(page(view), "objectName", "chatSend").active)
      page(view).send()
      compare(requestsOf("clipboard.send").length, 0)
    }

    function test_filesGoToTheDevice() {
      var view = chat()
      page(view).sendFiles(["/home/user/notes.md"], 0)
      var sent = requestsOf("share.files")
      compare(sent.length, 1)
      compare(sent[0].params.device, top.pixel)
      compare(sent[0].params.paths, ["/home/user/notes.md"])
    }

    // A paste with an image on the clipboard sends the image as a file, so
    // the phone shows it in its chat.
    function test_pastedImageGoesAsAFile() {
      var view = chat()
      var field = draft(view)
      verify(field.pasteTaker())
      tryVerify(function () { return requestsOf("share.files").length === 1 })
      var sent = requestsOf("share.files")
      compare(sent[0].params.device, top.pixel)
      compare(sent[0].params.paths, ["/run/user/1000/flux/paste-1.png"])
      compare(requestsOf("clipboard.send").length, 0)
    }

    // A text clipboard falls through, so Ctrl+V pastes the text.
    function test_textPasteReachesTheField() {
      var view = chat()
      var field = draft(view)
      mock.clipboardHasImage = false
      verify(!field.pasteTaker())
      mock.clipboardHasImage = true
      // A null path shows a toast and sends nothing.
      mock.failures = { "pasteFile": {} }
      verify(field.pasteTaker())
      tryVerify(function () {
        var t = findBy(view, "message", "The paste did not produce an image file.")
        return !!t && t.visible
      })
      compare(requestsOf("share.files").length, 0)
      mock.failures = {}
    }

    // Saved shows the saved clips of every device, and no files.
    function test_savedShowsEverySavedClip() {
      mock.setState(function (s) { s.clipboard.forEach(function (e) { e.pinned = e.id === "c3" || e.id === "c1" }) })
      var view = chat()
      page(view).savedOnly = true
      compare(keys(view), ["cc1", "cc3"])
    }

    // o opens Chat with the newest clipboard link in an empty draft.
    function test_openLinkFillsTheDraft() {
      var view = createTemporaryObject(viewComponent, top)
      tryVerify(function () { return view.allDevices.length > 0 })
      view.selectedId = top.pixel
      view.tab = "device"
      view.openLink()
      compare(view.currentTab.key, "chat")
      tryVerify(function () { var f = draft(view); return !!f && f.text === mock.clipboard[0].text })
      page(view).send()
      var sent = requestsOf("share.url")
      compare(sent.length, 1)
      compare(sent[0].params.url, mock.clipboard[0].text)
    }

    function test_offlineDeviceGetsNoLink() {
      var view = createTemporaryObject(viewComponent, top)
      tryVerify(function () { return view.allDevices.length > 0 })
      view.selectedId = top.pixel
      view.tab = "device"
      mock.updateDevice(top.pixel, function (d) { d.online = false; return d })
      view.openLink()
      compare(view.currentTab.key, "device")
    }

    // The keys of the pages before Chat still open a page.
    function test_oldPageKeys() {
      var view = chat()
      var pages = { overview: "device", commands: "device", clipboard: "chat", files: "chat", messages: "messages", notifications: "notifications" }
      for (var k in pages) {
        verify(view.showPage(k), k)
        compare(view.currentTab.key, pages[k], k)
      }
      verify(!view.showPage("nothing"))
    }
  }

  TestCase {
    name: "Access"
    when: mock.ready

    function init() {
      mock.state = mock.fixTimes(mock.fixture.state)
      mock.requests = []
    }

    // Remote desktop turns on and off for every device from the card. The
    // switch is the rule of the device.
    function test_remoteForEveryDevice() {
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      view.tab = "device"
      var card = null
      tryVerify(function () { card = findBy(page(view), "objectName", "accessCard"); return !!card })
      var turn = findBy(card, "objectName", "computer-remoteDesktop")
      compare(turn.text, "Turn on")
      turn.clicked()
      compare(requestsOf("settings.set")[0].params.key, "remoteDesktop")
      compare(requestsOf("settings.set")[0].params.value, true)
      tryCompare(turn, "text", "Turn off")
      findBy(card, "objectName", "toggle-remoteDesktop").toggled(false)
      var rule = requestsOf("device.settings.set")
      compare(rule.length, 1)
      compare(rule[0].params.device, top.pixel)
      compare(rule[0].params.key, "remoteDesktop")
      compare(rule[0].params.value, false)
    }

    function openCard() {
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      view.tab = "device"
      var card = null
      tryVerify(function () { card = findBy(page(view), "objectName", "accessCard"); return !!card })
      return { view: view, card: card }
    }

    // Turn on for Agent control asks first. Cancel sends nothing. Turn on in
    // the sheet sends 1 settings.set.
    function test_agentControlAsksFirst() {
      var o = openCard()
      var sheet = findBy(o.view, "objectName", "confirmSheet")
      var turn = findBy(o.card, "objectName", "computer-herdrControl")
      compare(turn.text, "Turn on")
      verify(!sheet.visible)
      turn.clicked()
      verify(sheet.visible)
      compare(findBy(sheet, "objectName", "confirmTitle").text, "Turn on Agent control?")
      verify(findBy(sheet, "objectName", "confirmText").text.indexOf("any command as your user through an agent") >= 0)
      compare(requestsOf("settings.set").length, 0)
      verify(findBy(sheet, "objectName", "confirmCancel").focus)
      findBy(sheet, "objectName", "confirmCancel").clicked()
      verify(!sheet.visible)
      compare(requestsOf("settings.set").length, 0)
      turn.clicked()
      keyClick(Qt.Key_Escape)
      verify(!sheet.visible)
      compare(requestsOf("settings.set").length, 0)
      turn.clicked()
      findBy(sheet, "objectName", "confirmOk").clicked()
      verify(!sheet.visible)
      var sent = requestsOf("settings.set")
      compare(sent.length, 1)
      compare(sent[0].params.key, "herdrControl")
      compare(sent[0].params.value, true)
      tryCompare(turn, "text", "Turn off")
    }

    function test_agentControlTurnOff() {
      mock.setState(function (s) { s.settings.herdrControl = true })
      var o = openCard()
      var sheet = findBy(o.view, "objectName", "confirmSheet")
      var turn = findBy(o.card, "objectName", "computer-herdrControl")
      compare(turn.text, "Turn off")
      turn.clicked()
      verify(!sheet.visible)
      var sent = requestsOf("settings.set")
      compare(sent.length, 1)
      compare(sent[0].params.key, "herdrControl")
      compare(sent[0].params.value, false)
    }

    function test_agentTerminalsHasNoKey() {
      var o = openCard()
      verify(!!findBy(o.card, "objectName", "access-herdrTerminals"))
      var key = findBy(o.card, "objectName", "computer-herdrTerminals")
      verify(!key || !key.visible)
    }
  }
  TestCase {
    name: "DevicePage"
    when: mock.ready

    function init() {
      mock.state = mock.fixTimes(mock.fixture.state)
      mock.requests = []
      mock.failures = {}
    }

    function openPage() {
      var view = createTemporaryObject(viewComponent, top)
      view.selectedId = top.pixel
      view.tab = "device"
      var card = null
      tryVerify(function () { card = findBy(page(view), "objectName", "accessCard"); return !!card })
      return view
    }

    // The visible texts of an item and its children.
    function texts(item, out) {
      if (!item || item.visible === false) return out
      if (typeof item.text === "string" && item.text !== "") out.push(item.text)
      for (var i = 0; i < item.children.length; i++) texts(item.children[i], out)
      return out
    }

    // The cards with a fill and a border that show on the page. The
    // streams are rows of 1 card, so a flat row is not a card.
    function cardsOf(item, out) {
      if (!item || item.visible === false) return out
      if (typeof item.objectName === "string" && /Card$/.test(item.objectName) && item.flat !== true) out.push(item.objectName)
      for (var i = 0; i < item.children.length; i++) cardsOf(item.children[i], out)
      return out
    }

    // AC80: each line starts with On. or Off. and has 1 sentence.
    function test_accessLinesStartWithOnOrOff() {
      mock.setState(function (s) { s.settings.herdr = true; s.settings.shareHome = false })
      var view = openPage()
      var keys = ["clipboard", "notifications", "shareHome", "remoteDesktop", "remoteInput", "herdr", "herdrControl", "herdrTerminals"]
      for (var i = 0; i < keys.length; i++) {
        var line = findBy(page(view), "objectName", "line-" + keys[i])
        verify(!!line, keys[i])
        verify(/^(On|Off)\. The phone (can|cannot) /.test(line.text), line.text)
        verify(/\.$/.test(line.text), line.text)
        compare(line.text.split(".").length, 3, line.text)
      }
      compare(findBy(page(view), "objectName", "line-herdr").text, "On. The phone can read agent panes.")
      compare(findBy(page(view), "objectName", "line-herdrControl").text, "Off. The phone can only read.")
      compare(findBy(page(view), "objectName", "line-herdrTerminals").text.indexOf("Off. "), 0)
    }

    // The line follows the setting of the device and of the computer.
    function test_accessLineFollowsTheSettings() {
      mock.setState(function (s) { s.settings.herdr = true; s.settings.herdrControl = true; s.settings.herdrTerminals = true })
      var view = openPage()
      var terminals = findBy(page(view), "objectName", "line-herdrTerminals")
      compare(terminals.text, "On. The phone can start terminals.")
      findBy(page(view), "objectName", "toggle-herdrTerminals").toggled(false)
      tryCompare(terminals, "text", "Off. The phone cannot start terminals.")
      findBy(page(view), "objectName", "toggle-herdrTerminals").toggled(true)
      tryCompare(terminals, "text", "On. The phone can start terminals.")
      findBy(page(view), "objectName", "computer-herdrControl").clicked()
      tryCompare(terminals, "text", "Off. The phone cannot start terminals, because this computer turned it off.")
    }

    // AC81: no text of the page uses global, globally, or rule.
    function test_noGlobalOrRuleInTheText() {
      var view = openPage()
      var all = texts(page(view), [])
      verify(all.length > 20)
      for (var i = 0; i < all.length; i++) verify(!/global|\brules?\b/i.test(all[i]), all[i])
    }

    // AC82: an online phone with no stream shows 3 cards. The build of
    // f6ed4ac showed 6: the device, Access, the camera, the mic, the
    // speaker, and Unpair.
    function test_fewerCardsWithNoStream() {
      mock.setState(function (s) { s.webcam = null; s.mic = null; s.screen = null; s.speaker = null; s.desktop = null; s.browse = [] })
      mock.updateDevice(top.pixel, function (d) { d.plugins = d.plugins.concat(["streamrequest", "speaker"]); return d })
      var view = openPage()
      var names = cardsOf(page(view), [])
      names.sort()
      compare(names, ["accessCard", "deviceCard", "streamsCard"])
      // The 3 idle streams stay on the page as rows of 1 card.
      verify(findBy(page(view), "objectName", "cameraCard").visible)
      verify(findBy(page(view), "objectName", "micCard").visible)
      verify(findBy(page(view), "objectName", "speakerCard").visible)
    }

    // Unpair is in the device card, and it still asks to confirm.
    function test_unpairIsInTheDeviceCard() {
      var view = openPage()
      var device = findBy(page(view), "objectName", "deviceCard")
      var unpair = findBy(device, "objectName", "unpairButton")
      verify(!!unpair && unpair.visible)
      verify(!findBy(page(view), "objectName", "unpairCard"))
      verify(view.unpairTarget === null)
      unpair.clicked()
      verify(view.unpairTarget !== null)
      compare(view.unpairTarget.id, top.pixel)
    }

    // The controls of the streams are in the card of the streams.
    function test_streamControlsAreInTheStreamsCard() {
      mock.setState(function (s) { s.webcam = null; s.mic = null })
      mock.updateDevice(top.pixel, function (d) { d.plugins = d.plugins.concat(["streamrequest"]); return d })
      var view = openPage()
      var streams = findBy(page(view), "objectName", "streamsCard")
      verify(!!findBy(streams, "objectName", "cameraCard"))
      verify(!!findBy(streams, "objectName", "micCard"))
      var start = findBy(findBy(streams, "objectName", "micCard"), "objectName", "startButton")
      verify(start.visible)
      start.clicked()
      compare(requestsOf("mic.start").length, 1)
    }
  }

  TestCase {
    name: "VideoRunner"
    when: mock.ready

    function init() {
      mock.state = mock.fixTimes(mock.fixture.state)
      mock.requests = []
      mock.failures = {}
    }

    function openDevicePage() {
      mock.setState(function (s) {
        s.webcam = null
        s.webcamRunner = {
          supported: true,
          state: "idle",
          cameras: [
            { device: "/dev/video0", name: "Integrated Camera" },
            { device: "/dev/video2", name: "USB Webcam" }
          ],
          selectedCamera: "/dev/video0",
          maxDuration: 15
        }
      })
      var view = createTemporaryObject(viewComponent, top)
      verify(view !== null)
      view.selectedId = top.pixel
      view.tab = "device"
      tryVerify(function () { return !!findBy(page(view), "objectName", "videoRunnerCard") })
      return view
    }

    function test_hiddenWhenUnsupported() {
      mock.setState(function (s) { s.webcamRunner = { supported: false, state: "idle", cameras: [], maxDuration: 15 } })
      var view = createTemporaryObject(viewComponent, top)
      verify(view !== null)
      view.selectedId = top.pixel
      view.tab = "device"
      tryVerify(function () { return !!findBy(page(view), "objectName", "accessCard") })
      var card = findBy(page(view), "objectName", "videoRunnerCard")
      verify(!card || !card.visible)
    }

    function test_idleRecordPreviewRunStopAndErrorFlow() {
      var view = openDevicePage()
      var card = findBy(page(view), "objectName", "videoRunnerCard")
      verify(card.visible)

      // Idle -> Record
      var recBtn = findBy(card, "objectName", "recordButton")
      verify(recBtn.visible)
      recBtn.clicked()
      compare(requestsOf("runner.record").length, 1)
      compare(requestsOf("runner.record")[0].params.device, "/dev/video0")
      tryVerify(function () { return card.isRecording })

      // Recording -> Stop & Preview
      var stopRecBtn = findBy(card, "objectName", "stopRecordButton")
      verify(stopRecBtn.visible)
      stopRecBtn.clicked()
      compare(requestsOf("runner.record.stop").length, 1)
      tryVerify(function () { return card.isPreview })

      // Preview -> Start Runner
      var startBtn = findBy(card, "objectName", "startRunnerButton")
      verify(startBtn.visible)
      startBtn.clicked()
      compare(requestsOf("runner.start").length, 1)
      tryVerify(function () { return card.isRunning })

      // Running -> Stop Runner
      var stopRunBtn = findBy(card, "objectName", "stopRunnerButton")
      verify(stopRunBtn.visible)
      stopRunBtn.clicked()
      compare(requestsOf("runner.stop").length, 1)
      tryVerify(function () { return card.isIdle })

      // Error -> Try again
      mock.setState(function (s) {
        s.webcamRunner.state = "error"
        s.webcamRunner.error = "v4l2loopback is not loaded"
      })
      tryVerify(function () { return card.isError })
      var recoverBtn = findBy(card, "objectName", "recoverButton")
      verify(recoverBtn.visible)
      recoverBtn.clicked()
      compare(requestsOf("runner.discard").length, 1)
      tryVerify(function () { return card.isIdle })
    }

    function test_phoneWebcamConflictPromptsReplace() {
      var view = openDevicePage()
      mock.setState(function (s) {
        s.webcam = JSON.parse(JSON.stringify(mock.fixture.state.webcam))
        s.webcamRunner.state = "preview"
        s.webcamRunner.width = 1280
        s.webcamRunner.height = 720
        s.webcamRunner.fps = 30
        s.webcamRunner.duration = 4.0
      })
      var card = findBy(page(view), "objectName", "videoRunnerCard")
      tryVerify(function () { return card.isPreview && card.phoneWebcamActive })
      var startBtn = findBy(card, "objectName", "startRunnerButton")
      compare(startBtn.text, "Stop Phone & Start")
      startBtn.clicked()
      compare(requestsOf("runner.start").length, 1)
      compare(requestsOf("runner.start")[0].params.replace, true)
    }
  }
}
