import QtQuick
import QtQuick.Layouts
import ".."

// Webcam Video Runner: records up to 15 seconds from a physical Linux webcam,
// previews the clip, and loops it forward-and-backward on Flux Camera.
Card {
  id: root
  property bool flat: false
  color: flat ? "transparent" : Theme.bg2
  border.width: flat ? 0 : 1
  Rectangle {
    visible: root.flat && root.y > 0
    width: parent.width
    height: 1
    color: Theme.bg3
  }

  property var view: null
  property var runner: null
  property bool phoneWebcamActive: false

  readonly property var stateObj: runner || ({})
  readonly property string runnerState: stateObj.state || "idle"
  readonly property bool isIdle: runnerState === "idle"
  readonly property bool isRecording: runnerState === "recording"
  readonly property bool isPreview: runnerState === "preview"
  readonly property bool isStarting: runnerState === "starting"
  readonly property bool isRunning: runnerState === "running"
  readonly property bool isError: runnerState === "error"
  readonly property var cameras: Array.isArray(stateObj.cameras) ? stateObj.cameras : []
  readonly property string selectedCamera: stateObj.selectedCamera || ""
  readonly property int maxDuration: stateObj.maxDuration || 15
  readonly property string clipUrl: Fmt.fileUrl(stateObj.clipPath || "")
  readonly property string previewUrl: Fmt.fileUrl(stateObj.previewPath || "")

  property int remainingSeconds: maxDuration
  property double elapsedFraction: 0
  property var mediaPlayer: null
  property bool multimediaAvailable: true

  function updateCountdown() {
    if (!isRecording || !stateObj.startedAt) {
      remainingSeconds = maxDuration
      elapsedFraction = 0
      return
    }
    var elapsed = Math.max(0, (Date.now() - stateObj.startedAt) / 1000.0)
    remainingSeconds = Math.max(0, Math.ceil(maxDuration - elapsed))
    elapsedFraction = Math.min(1.0, elapsed / maxDuration)
  }

  onIsRecordingChanged: updateCountdown()
  onRunnerChanged: if (isRecording) updateCountdown()

  Timer {
    interval: 200
    running: root.isRecording
    repeat: true
    onTriggered: root.updateCountdown()
  }

  // Dynamically create QtMultimedia MediaPlayer + VideoOutput so hosts
  // without qt6-multimedia still load the shared QML cleanly.
  function syncPreviewPlayer() {
    if (!isPreview || clipUrl === "") {
      if (mediaPlayer) {
        try {
          mediaPlayer.stop()
          mediaPlayer.source = ""
        } catch (e) {}
      }
      return
    }
    if (!multimediaAvailable) return
    if (!mediaPlayer) {
      try {
        var item = Qt.createQmlObject(
          'import QtQuick; import QtMultimedia; Item { ' +
          '  anchors.fill: parent; ' +
          '  property alias source: player.source; ' +
          '  function replay() { player.position = 0; player.play() } ' +
          '  function stop() { player.stop() } ' +
          '  MediaPlayer { id: player; videoOutput: vo; loops: MediaPlayer.Infinite; autoPlay: true } ' +
          '  VideoOutput { id: vo; anchors.fill: parent; fillMode: VideoOutput.PreserveAspectFit } ' +
          '}',
          previewHost, "runnerPreviewPlayer"
        )
        mediaPlayer = item
      } catch (e) {
        multimediaAvailable = false
        return
      }
    }
    if (mediaPlayer) {
      mediaPlayer.source = clipUrl
      mediaPlayer.replay()
    }
  }

  onIsPreviewChanged: Qt.callLater(syncPreviewPlayer)
  onClipUrlChanged: Qt.callLater(syncPreviewPlayer)

  function callRunner(method, params) {
    if (!view) return
    view.call(method, params || ({}))
  }

  implicitHeight: col.implicitHeight + 38

  Column {
    id: col
    anchors.left: parent.left
    anchors.right: parent.right
    anchors.top: parent.top
    anchors.margins: 19
    spacing: 12

    Row {
      width: parent.width
      spacing: 8
      CardTitle {
        icon: "video"
        text: "Webcam video runner"
        live: root.isRunning
      }
      Rectangle {
        visible: root.isRunning || root.isStarting || root.isPreview
        anchors.verticalCenter: parent.verticalCenter
        radius: 4
        color: Qt.rgba(Theme.warn.r, Theme.warn.g, Theme.warn.b, 0.18)
        implicitWidth: badgeText.implicitWidth + 12
        implicitHeight: badgeText.implicitHeight + 4
        Txt {
          id: badgeText
          anchors.centerIn: parent
          text: "PRERECORDED"
          color: Theme.warn
          font.pixelSize: 10
          font.weight: Font.Bold
        }
      }
      Rectangle {
        visible: root.isRecording
        anchors.verticalCenter: parent.verticalCenter
        radius: 4
        color: Qt.rgba(Theme.err.r, Theme.err.g, Theme.err.b, 0.18)
        implicitWidth: recBadgeRow.implicitWidth + 12
        implicitHeight: recBadgeRow.implicitHeight + 4
        Row {
          id: recBadgeRow
          anchors.centerIn: parent
          spacing: 5
          Rectangle {
            width: 7; height: 7; radius: 3.5
            color: Theme.err
            anchors.verticalCenter: parent.verticalCenter
          }
          Txt {
            text: "RECORDING · " + root.remainingSeconds + "s"
            color: Theme.err
            font.pixelSize: 10
            font.weight: Font.Bold
          }
        }
      }
    }

    // A. Idle state: camera selection + Record button
    Column {
      visible: root.isIdle
      width: parent.width
      spacing: 10

      Txt {
        width: parent.width
        visible: root.cameras.length === 0
        text: "No physical webcam found. Connect a camera and refresh."
        color: Theme.dim
        wrapMode: Text.Wrap
      }

      Flow {
        width: parent.width
        visible: root.cameras.length > 0
        spacing: 6
        Repeater {
          model: root.cameras
          delegate: Chip {
            required property var modelData
            text: modelData.name || modelData.device
            selected: root.selectedCamera === modelData.device
            onClicked: root.callRunner("runner.select", { device: modelData.device })
          }
        }
      }

      Row {
        spacing: 8
        OutlineButton {
          objectName: "recordButton"
          icon: "record"
          text: "Record (" + root.maxDuration + "s max)"
          active: root.selectedCamera !== ""
          onClicked: root.callRunner("runner.record", { device: root.selectedCamera })
        }
        OutlineButton {
          objectName: "refreshCamerasButton"
          icon: "refresh"
          text: "Refresh"
          onClicked: root.callRunner("runner.cameras", {})
        }
      }
    }

    // B. Recording state: countdown + progress + Stop/Cancel
    Column {
      visible: root.isRecording
      width: parent.width
      spacing: 10

      Txt {
        width: parent.width
        text: "Recording from " + root.selectedCamera + " · " + root.remainingSeconds + "s remaining"
        font.weight: Font.DemiBold
        wrapMode: Text.Wrap
      }
      Bar {
        width: parent.width
        height: 6
        fill: Theme.err
        value: root.elapsedFraction
      }
      Row {
        spacing: 8
        OutlineButton {
          objectName: "stopRecordButton"
          icon: "stop"
          text: "Stop & Preview"
          onClicked: root.callRunner("runner.record.stop", {})
        }
        OutlineButton {
          objectName: "cancelRecordButton"
          icon: "close"
          text: "Cancel"
          onClicked: root.callRunner("runner.record.cancel", {})
        }
      }
    }

    // C. Preview state: video player + Replay / Retake / Start Runner
    Column {
      visible: root.isPreview
      width: parent.width
      spacing: 10

      Rectangle {
        id: previewHost
        width: parent.width
        height: 180
        radius: 6
        color: Theme.bg3
        clip: true
        Image {
          visible: (!root.multimediaAvailable || !root.mediaPlayer) && root.previewUrl !== ""
          anchors.fill: parent
          source: root.previewUrl
          fillMode: Image.PreserveAspectFit
        }
        Txt {
          visible: (!root.multimediaAvailable || !root.mediaPlayer) && root.previewUrl === ""
          anchors.centerIn: parent
          text: "Prerecorded clip ready"
          color: Theme.dim
        }
      }

      Txt {
        width: parent.width
        text: {
          var s = root.stateObj
          var parts = ["Prerecorded clip"]
          if (s.width && s.height) parts.push(s.width + "×" + s.height)
          if (s.fps) parts.push(s.fps + " fps")
          if (s.duration) parts.push(Number(s.duration).toFixed(1) + "s")
          return parts.join(" · ")
        }
        color: Theme.dim
      }

      Txt {
        width: parent.width
        visible: root.phoneWebcamActive
        text: "Phone camera is currently live on Flux Camera. Starting the runner will stop it."
        color: Theme.warn
        wrapMode: Text.Wrap
      }

      Row {
        spacing: 8
        OutlineButton {
          objectName: "replayButton"
          icon: "refresh"
          text: "Replay"
          active: !!root.mediaPlayer
          onClicked: if (root.mediaPlayer) root.mediaPlayer.replay()
        }
        OutlineButton {
          objectName: "retakeButton"
          icon: "close"
          text: "Retake"
          onClicked: root.callRunner("runner.discard", {})
        }
        OutlineButton {
          objectName: "startRunnerButton"
          icon: "play"
          text: root.phoneWebcamActive ? "Stop Phone & Start" : "Start Runner"
          onClicked: root.callRunner("runner.start", { replace: root.phoneWebcamActive })
        }
      }
    }

    // D. Starting / Running state: prerecorded indicator + Stop Runner
    Item {
      visible: root.isStarting || root.isRunning
      width: parent.width
      height: Math.max(runText.implicitHeight, runBtn.implicitHeight)

      Column {
        id: runText
        anchors.left: parent.left
        anchors.right: runBtn.left
        anchors.rightMargin: 14
        anchors.verticalCenter: parent.verticalCenter
        spacing: 2
        Txt {
          width: parent.width
          text: root.isRunning
            ? "Prerecorded video is looping forward & reverse as " + (root.stateObj.virtualLabel || "Flux Camera")
            : "Preparing ping-pong playback…"
          font.weight: root.isRunning ? Font.DemiBold : Font.Normal
          color: root.isRunning ? Theme.fg : Theme.dim
          wrapMode: Text.Wrap
        }
        Txt {
          width: parent.width
          visible: root.isRunning
          text: {
            var s = root.stateObj
            var parts = [s.virtualDevice || ""]
            if (s.width && s.height) parts.push(s.width + "×" + s.height)
            if (s.fps) parts.push(s.fps + " fps")
            parts.push("ping-pong loop")
            return parts.filter(function (p) { return p !== "" }).join(" · ")
          }
          color: Theme.dim
          elide: Text.ElideRight
        }
      }

      OutlineButton {
        id: runBtn
        objectName: "stopRunnerButton"
        anchors.right: parent.right
        anchors.verticalCenter: parent.verticalCenter
        icon: "stop"
        text: "Stop Runner"
        onClicked: root.callRunner("runner.stop", {})
      }
    }

    // E. Error state: clear message + recovery actions
    Column {
      visible: root.isError
      width: parent.width
      spacing: 10
      Txt {
        width: parent.width
        text: root.stateObj.error || "Webcam Video Runner failed"
        color: Theme.err
        wrapMode: Text.Wrap
      }
      Row {
        spacing: 8
        OutlineButton {
          objectName: "retryRunnerButton"
          visible: root.clipUrl !== ""
          icon: "play"
          text: root.phoneWebcamActive ? "Stop Phone & Retry" : "Retry"
          onClicked: root.callRunner("runner.start", { replace: root.phoneWebcamActive })
        }
        OutlineButton {
          objectName: "recoverButton"
          icon: "refresh"
          text: root.clipUrl !== "" ? "Discard" : "Try again"
          onClicked: root.callRunner("runner.discard", {})
        }
        OutlineButton {
          icon: "webcam"
          text: "Refresh cameras"
          onClicked: root.callRunner("runner.cameras", {})
        }
      }
    }
  }
}
