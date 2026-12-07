import FluxKit
import Observation
import UIKit
import UserNotifications

/// The APNs token lives only in memory. The consent belongs to the pairing,
/// not to a device ID that another computer could claim after unpairing.
@MainActor
@Observable
final class WakeAlerts: FluxPlugin {
    static var supported: Bool { Bundle.main.object(forInfoDictionaryKey: "FluxWakeAlerts") as? Bool == true }
    nonisolated let incoming: [String] = []
    nonisolated let outgoing = [PacketType.fluxPushRegister]

    private weak var core: FluxCore?
    private(set) var enabledIds: Set<String> = []
    private(set) var registrationFailed = false
    @ObservationIgnored private var token: String?
    @ObservationIgnored private var permitted: Bool?
    @ObservationIgnored private var permissionTask: Task<Void, Never>?

    func start(_ core: FluxCore) {
        self.core = core
        readPairings()
        refresh()
    }

    private func readPairings() {
        enabledIds = Set(core?.trust.all().filter(\.wakeAlerts).map(\.id) ?? [])
    }

    func setEnabled(_ on: Bool, for id: String) {
        guard let core, core.withDevice(id, { device in
            guard device.paired else { return false }
            core.trust.update(id) { $0.wakeAlerts = on }
            return true
        }) == true else { return }
        readPairings()
        if !on { sync(id) }
        refresh(requestPermission: on)
    }

    // The same authenticated device can replace a still-open link; observing
    // just the UI's online/offline state would miss that reconnect.
    nonisolated func onConnected(_ device: Device) {
        let id = device.id
        DispatchQueue.main.async { self.sync(id) }
    }

    nonisolated func onDisconnected(_ device: Device) {
        guard !device.paired else { return }
        DispatchQueue.main.async {
            self.readPairings()
            if self.enabledIds.isEmpty { self.stopRegistration() }
        }
    }

    nonisolated func handle(_ packet: Packet, from device: Device) {} // Outgoing only.

    func refresh(requestPermission: Bool = false) {
        permissionTask?.cancel()
        guard core?.enabled == true, !enabledIds.isEmpty else {
            stopRegistration()
            return
        }
        permitted = nil
        permissionTask = Task {
            let center = UNUserNotificationCenter.current()
            if requestPermission, await center.notificationSettings().authorizationStatus == .notDetermined {
                _ = try? await center.requestAuthorization(options: [.alert, .sound, .badge])
                NotificationAccess.shared.refresh()
            }
            let status = await center.notificationSettings().authorizationStatus
            guard !Task.isCancelled else { return }
            permitted = NotificationAccess.isOn(status)
            if permitted == true {
                // Ask APNs again even with a prior token; the token can rotate.
                UIApplication.shared.registerForRemoteNotifications()
            } else {
                unregister()
            }
            syncConnected()
        }
    }

    func stopRegistration() {
        permissionTask?.cancel()
        permitted = false
        unregister()
    }

    private func unregister() {
        token = nil
        registrationFailed = false
        if UIApplication.shared.isRegisteredForRemoteNotifications {
            UIApplication.shared.unregisterForRemoteNotifications()
        }
    }

    func registered(_ bytes: Data) {
        guard !bytes.isEmpty else { return }
        guard core?.enabled == true, !enabledIds.isEmpty, permitted != false else {
            // A registration requested before opt-out can complete afterward.
            unregister()
            return
        }
        token = bytes.map { String(format: "%02x", $0) }.joined()
        registrationFailed = false
        syncConnected()
    }

    func failed() {
        token = nil
        registrationFailed = true
    }

    func syncConnected() {
        for id in core?.connectedPairedIds(accepting: PacketType.fluxPushRegister) ?? [] { sync(id) }
    }

    private func sync(_ id: String) {
        guard let core else { return }
        let herdr = core.plugin(HerdrPlugin.self)?.model
        core.withDevice(id) { device in
            guard device.paired, device.online, device.accepts(PacketType.fluxPushRegister),
                  let paired = core.trust.get(id) else { return }
            if let packet = Self.registration(enabled: paired.wakeAlerts && core.enabled, permitted: permitted, token: token,
                                               agentInput: herdr?.inputAlerts ?? false, agentDone: herdr?.doneAlerts ?? false) {
                device.send(packet)
            }
        }
    }

    /// nil means wait: an undetermined permission or delayed APNs callback
    /// must not erase work queued for a still-opted-in iPhone.
    nonisolated static func registration(enabled: Bool, permitted: Bool?, token: String?, agentInput: Bool, agentDone: Bool) -> Packet? {
        guard enabled, permitted != false else { return Packet(PacketType.fluxPushRegister, ["token": ""]) }
        guard permitted == true, let token else { return nil }
        return Packet(PacketType.fluxPushRegister, ["token": token, "agentInput": agentInput, "agentDone": agentDone])
    }
}
