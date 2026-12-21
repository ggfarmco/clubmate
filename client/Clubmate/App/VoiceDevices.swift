import AVFoundation
import CoreAudio
import Foundation

import ClubmateKit

enum VoiceRoute {
    static let headphonesDataSource: UInt32 = 0x6864_706E

    static func headphones(transport: UInt32, dataSource: UInt32?, terminal: UInt32?) -> Bool {
        if transport == kAudioDeviceTransportTypeBluetooth || transport == kAudioDeviceTransportTypeBluetoothLE { return true }
        if transport == kAudioDeviceTransportTypeBuiltIn { return dataSource == headphonesDataSource }
        return terminal == kAudioStreamTerminalTypeHeadphones
    }

    static func defaultOutput() -> AudioObjectID? {
        var device = AudioObjectID(kAudioObjectUnknown)
        guard read(AudioObjectID(kAudioObjectSystemObject), kAudioHardwarePropertyDefaultOutputDevice, kAudioObjectPropertyScopeGlobal, &device), device != kAudioObjectUnknown else { return nil }
        return device
    }

    static func defaultInput() -> AudioObjectID? {
        var device = AudioObjectID(kAudioObjectUnknown)
        guard read(AudioObjectID(kAudioObjectSystemObject), kAudioHardwarePropertyDefaultInputDevice, kAudioObjectPropertyScopeGlobal, &device), device != kAudioObjectUnknown else { return nil }
        return device
    }

    static func input(uid: String) -> AudioObjectID? {
        guard !uid.isEmpty else { return nil }
        var address = AudioObjectPropertyAddress(mSelector: kAudioHardwarePropertyTranslateUIDToDevice, mScope: kAudioObjectPropertyScopeGlobal, mElement: kAudioObjectPropertyElementMain)
        var name = uid as CFString
        var device = AudioObjectID(kAudioObjectUnknown)
        var size = UInt32(MemoryLayout<AudioObjectID>.size)
        let status = withUnsafeMutablePointer(to: &name) {
            AudioObjectGetPropertyData(AudioObjectID(kAudioObjectSystemObject), &address, UInt32(MemoryLayout<CFString>.size), $0, &size, &device)
        }
        return status == noErr && device != kAudioObjectUnknown ? device : nil
    }

    static func echoCancellable(microphone: String) -> Bool {
        guard let output = defaultOutput(), let input = defaultInput(), input == builtInInput(), (self.input(uid: microphone) ?? input) == input else { return false }
        var transport: UInt32 = 0
        return read(output, kAudioDevicePropertyTransportType, kAudioObjectPropertyScopeGlobal, &transport) && transport == kAudioDeviceTransportTypeBuiltIn && !headphones()
    }

    static func transport(_ device: AudioObjectID?) -> String {
        var transport: UInt32 = 0
        guard let device, read(device, kAudioDevicePropertyTransportType, kAudioObjectPropertyScopeGlobal, &transport) else { return "none" }
        return name(transport: transport)
    }

    static func name(transport: UInt32) -> String {
        String(decoding: [24, 16, 8, 0].map { UInt8(truncatingIfNeeded: transport >> $0) }, as: UTF8.self)
    }

    static func builtInInput() -> AudioObjectID? {
        var address = AudioObjectPropertyAddress(mSelector: kAudioHardwarePropertyDevices, mScope: kAudioObjectPropertyScopeGlobal, mElement: kAudioObjectPropertyElementMain)
        var size: UInt32 = 0
        guard AudioObjectGetPropertyDataSize(AudioObjectID(kAudioObjectSystemObject), &address, 0, nil, &size) == noErr else { return nil }
        var devices = [AudioObjectID](repeating: 0, count: Int(size) / MemoryLayout<AudioObjectID>.size)
        guard AudioObjectGetPropertyData(AudioObjectID(kAudioObjectSystemObject), &address, 0, nil, &size, &devices) == noErr else { return nil }
        return devices.first { device in
            var transport: UInt32 = 0
            guard read(device, kAudioDevicePropertyTransportType, kAudioObjectPropertyScopeGlobal, &transport), transport == kAudioDeviceTransportTypeBuiltIn else { return false }
            var streams = AudioObjectPropertyAddress(mSelector: kAudioDevicePropertyStreams, mScope: kAudioObjectPropertyScopeInput, mElement: kAudioObjectPropertyElementMain)
            var streamSize: UInt32 = 0
            return AudioObjectGetPropertyDataSize(device, &streams, 0, nil, &streamSize) == noErr && streamSize > 0
        }
    }

    static func headphones() -> Bool {
        guard let device = defaultOutput() else { return false }
        var transport: UInt32 = 0
        guard read(device, kAudioDevicePropertyTransportType, kAudioObjectPropertyScopeGlobal, &transport) else { return false }
        var source: UInt32 = 0
        let dataSource = read(device, kAudioDevicePropertyDataSource, kAudioObjectPropertyScopeOutput, &source) ? source : nil
        return headphones(transport: transport, dataSource: dataSource, terminal: terminal(device))
    }

    private static func terminal(_ device: AudioObjectID) -> UInt32? {
        var address = AudioObjectPropertyAddress(mSelector: kAudioDevicePropertyStreams, mScope: kAudioObjectPropertyScopeOutput, mElement: kAudioObjectPropertyElementMain)
        var size: UInt32 = 0
        guard AudioObjectGetPropertyDataSize(device, &address, 0, nil, &size) == noErr, size >= UInt32(MemoryLayout<AudioStreamID>.size) else { return nil }
        var streams = [AudioStreamID](repeating: 0, count: Int(size) / MemoryLayout<AudioStreamID>.size)
        guard AudioObjectGetPropertyData(device, &address, 0, nil, &size, &streams) == noErr, let stream = streams.first else { return nil }
        var terminal: UInt32 = 0
        return read(stream, kAudioStreamPropertyTerminalType, kAudioObjectPropertyScopeGlobal, &terminal) ? terminal : nil
    }

    static func read<T>(_ object: AudioObjectID, _ selector: AudioObjectPropertySelector, _ scope: AudioObjectPropertyScope, _ value: inout T) -> Bool {
        var address = AudioObjectPropertyAddress(mSelector: selector, mScope: scope, mElement: kAudioObjectPropertyElementMain)
        var size = UInt32(MemoryLayout<T>.size)
        return AudioObjectGetPropertyData(object, &address, 0, nil, &size, &value) == noErr
    }
}

@MainActor
final class VoiceDeviceWatcher: VoiceDevices {
    private var onChange: (@MainActor () -> Void)?
    private var outputListener: AudioObjectPropertyListenerBlock?
    private var sourceListener: (AudioObjectID, AudioObjectPropertyListenerBlock)?
    private var micObservation: NSKeyValueObservation?
    private var listObservers: [NSObjectProtocol] = []

    private static var inputAddress = AudioObjectPropertyAddress(mSelector: kAudioHardwarePropertyDefaultInputDevice, mScope: kAudioObjectPropertyScopeGlobal, mElement: kAudioObjectPropertyElementMain)
    private static var outputAddress = AudioObjectPropertyAddress(mSelector: kAudioHardwarePropertyDefaultOutputDevice, mScope: kAudioObjectPropertyScopeGlobal, mElement: kAudioObjectPropertyElementMain)
    private static var sourceAddress = AudioObjectPropertyAddress(mSelector: kAudioDevicePropertyDataSource, mScope: kAudioObjectPropertyScopeOutput, mElement: kAudioObjectPropertyElementMain)

    func headphones() -> Bool {
        VoiceRoute.headphones()
    }

    func micBusy() -> Bool {
        AVCaptureDevice.default(for: .audio)?.isInUseByAnotherApplication ?? false
    }

    func microphones() -> [VoiceMicrophone] {
        let standard = AVCaptureDevice.default(for: .audio)?.uniqueID
        return AVCaptureDevice.DiscoverySession(deviceTypes: [.microphone], mediaType: .audio, position: .unspecified).devices.filter { !$0.uniqueID.hasPrefix("CADefaultDeviceAggregate") }.map { device in
            let transport = UInt32(bitPattern: device.transportType)
            let headset = transport == kAudioDeviceTransportTypeBluetooth || transport == kAudioDeviceTransportTypeBluetoothLE
            return VoiceMicrophone(id: device.uniqueID, name: device.localizedName, headset: headset, isDefault: device.uniqueID == standard)
        }
    }

    func watchMicrophones(onChange: @escaping @MainActor () -> Void) {
        guard listObservers.isEmpty else { return }
        listObservers = [AVCaptureDevice.wasConnectedNotification, AVCaptureDevice.wasDisconnectedNotification].map { name in
            NotificationCenter.default.addObserver(forName: name, object: nil, queue: .main) { _ in MainActor.assumeIsolated { onChange() } }
        }
        AudioObjectAddPropertyListenerBlock(AudioObjectID(kAudioObjectSystemObject), &Self.inputAddress, .main) { _, _ in
            MainActor.assumeIsolated { onChange() }
        }
    }

    func watch(onChange: @escaping @MainActor () -> Void) {
        unwatch()
        self.onChange = onChange
        let listener: AudioObjectPropertyListenerBlock = { [weak self] _, _ in
            MainActor.assumeIsolated { self?.outputChanged() }
        }
        if AudioObjectAddPropertyListenerBlock(AudioObjectID(kAudioObjectSystemObject), &Self.outputAddress, .main, listener) == noErr { outputListener = listener }
        watchSource()
        micObservation = AVCaptureDevice.default(for: .audio)?.observe(\.isInUseByAnotherApplication, options: [.new]) { [weak self] _, _ in
            DispatchQueue.main.async { MainActor.assumeIsolated { self?.onChange?() } }
        }
    }

    func unwatch() {
        if let outputListener { AudioObjectRemovePropertyListenerBlock(AudioObjectID(kAudioObjectSystemObject), &Self.outputAddress, .main, outputListener) }
        outputListener = nil
        unwatchSource()
        micObservation?.invalidate()
        micObservation = nil
        onChange = nil
    }

    private func outputChanged() {
        watchSource()
        onChange?()
    }

    private func watchSource() {
        unwatchSource()
        guard let device = VoiceRoute.defaultOutput() else { return }
        let listener: AudioObjectPropertyListenerBlock = { [weak self] _, _ in
            MainActor.assumeIsolated { self?.onChange?() }
        }
        if AudioObjectAddPropertyListenerBlock(device, &Self.sourceAddress, .main, listener) == noErr { sourceListener = (device, listener) }
    }

    private func unwatchSource() {
        if let (device, listener) = sourceListener { AudioObjectRemovePropertyListenerBlock(device, &Self.sourceAddress, .main, listener) }
        sourceListener = nil
    }
}
