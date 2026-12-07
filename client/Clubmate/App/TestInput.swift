import AppKit
import ObjectiveC

import ClubmateKit

@MainActor
enum TestKeyWindow {
    private(set) static var current: NSWindow?
    private(set) static var main: NSWindow?
    private static weak var requested: NSWindow?
    private static var announced = Set<Int>()

    static func install() {
        swap(NSWindow.self, #selector(getter: NSWindow.isKeyWindow), #selector(NSWindow.test_isKeyWindow))
        swap(NSWindow.self, #selector(getter: NSWindow.isMainWindow), #selector(NSWindow.test_isMainWindow))
        swap(NSWindow.self, #selector(NSWindow.makeKey), #selector(NSWindow.test_makeKey))
        swap(NSWindow.self, #selector(NSWindow.makeKeyAndOrderFront(_:)), #selector(NSWindow.test_makeKeyAndOrderFront(_:)))
        swap(NSApplication.self, #selector(getter: NSApplication.keyWindow), #selector(NSApplication.test_keyWindow))
        swap(NSApplication.self, #selector(getter: NSApplication.mainWindow), #selector(NSApplication.test_mainWindow))
        swap(NSApplication.self, #selector(NSApplication.activate(ignoringOtherApps:)), #selector(NSApplication.test_activate(ignoringOtherApps:)))
        swap(NSApplication.self, #selector(NSApplication.activate as (NSApplication) -> () -> Void), #selector(NSApplication.test_activateQuietly))
        swap(NSApplication.self, #selector(getter: NSApplication.isActive), #selector(NSApplication.test_isActive))
        swap(NSMenu.self, #selector(NSMenu.popUp(positioning:at:in:)), #selector(NSMenu.test_popUp(positioning:at:in:)))
        swap(object_getClass(NSMenu.self)!, #selector(NSMenu.popUpContextMenu(_:with:for:)), #selector(NSMenu.test_popUpContextMenu(_:with:for:)))
        if let cursor = object_getClass(NSCursor.self), class_getInstanceMethod(cursor, NSCursor.hiddenSelector) != nil {
            swap(cursor, NSCursor.hiddenSelector, #selector(NSCursor.test_isHidden))
        }
        NotificationCenter.default.addObserver(forName: NSMenu.didBeginTrackingNotification, object: nil, queue: nil) { note in
            nonisolated(unsafe) let menu = note.object as? NSMenu
            MainActor.assumeIsolated { menu.map(TestMenus.tracking) }
        }
    }

    private static func swap(_ cls: AnyClass, _ original: Selector, _ replacement: Selector) {
        guard let a = class_getInstanceMethod(cls, original), let b = class_getInstanceMethod(cls, replacement) else {
            fatalError("test input: cannot swizzle \(original)")
        }
        if class_addMethod(cls, original, method_getImplementation(b), method_getTypeEncoding(b)) {
            class_replaceMethod(cls, replacement, method_getImplementation(a), method_getTypeEncoding(a))
        } else {
            method_exchangeImplementations(a, b)
        }
    }

    static func request(_ window: NSWindow) {
        guard window.canBecomeKey else { return }
        requested = window
        sync()
    }

    static func sync() {
        let base = (requested.flatMap { $0.isVisible ? $0 : nil }) ?? workspaceWindow()
        var key = base
        while let sheet = key?.attachedSheet, sheet.isVisible { key = sheet }
        let main = base.flatMap { $0.canBecomeMain && $0.sheetParent == nil && !($0 is NSPanel) && !$0.isPopover ? $0 : nil } ?? workspaceWindow()
        if main !== self.main {
            let old = self.main
            changing(["mainWindow"], [old, main].compactMap { $0 }, ["isMainWindow", "mainWindow"]) { self.main = main }
            old?.resignMain()
            main?.becomeMain()
        }
        if key !== current {
            let old = current
            changing(["keyWindow"], [old, key].compactMap { $0 }, ["isKeyWindow", "keyWindow"]) { current = key }
            if key?.parent == nil || key?.parent !== old { old?.resignKey() }
            key?.becomeKey()
            if old == nil, key != nil { NotificationCenter.default.post(name: NSApplication.didBecomeActiveNotification, object: NSApp) }
        }
    }

    static func announce() {
        sync()
        guard let current, announced.insert(current.windowNumber).inserted else { return }
        if !current.isPopover { current.resignKey() }
        current.becomeKey()
    }

    private static func changing(_ appKeys: [String], _ windows: [NSWindow], _ windowKeys: [String], _ change: () -> Void) {
        appKeys.forEach { NSApp.willChangeValue(forKey: $0) }
        windows.forEach { window in windowKeys.forEach { window.willChangeValue(forKey: $0) } }
        change()
        windows.forEach { window in windowKeys.forEach { window.didChangeValue(forKey: $0) } }
        appKeys.forEach { NSApp.didChangeValue(forKey: $0) }
    }

    private static func workspaceWindow() -> NSWindow? {
        NSApp.windows.first { $0.isVisible && $0.styleMask.contains(.titled) && !($0 is NSPanel) && $0.sheetParent == nil && $0.identifier != BrowserWindowHost.identifier }
    }
}

extension NSWindow {
    var isPopover: Bool { String(describing: type(of: self)).contains("Popover") }
    var isAlert: Bool { String(describing: type(of: self)).contains("Alert") }

    @objc func test_isKeyWindow() -> Bool {
        MainActor.assumeIsolated { TestKeyWindow.current === self }
    }

    @objc func test_isMainWindow() -> Bool {
        MainActor.assumeIsolated { TestKeyWindow.main === self }
    }

    @objc func test_makeKey() {
        test_makeKey()
        MainActor.assumeIsolated { TestKeyWindow.request(self) }
    }

    @objc func test_makeKeyAndOrderFront(_ sender: Any?) {
        test_makeKeyAndOrderFront(sender)
        MainActor.assumeIsolated { TestKeyWindow.request(self) }
    }
}

extension NSApplication {
    @objc func test_keyWindow() -> NSWindow? {
        MainActor.assumeIsolated { TestKeyWindow.current }
    }

    @objc func test_mainWindow() -> NSWindow? {
        MainActor.assumeIsolated { TestKeyWindow.main }
    }

    @objc func test_isActive() -> Bool { true }

    @objc func test_activate(ignoringOtherApps: Bool) {}

    @objc func test_activateQuietly() {}
}

extension NSCursor {
    static let hiddenSelector = NSSelectorFromString("_isHidden")

    @objc class func test_isHidden() -> Bool { false }
}

extension NSMenu {
    @MainActor @objc func test_popUp(positioning item: NSMenuItem?, at location: NSPoint, in view: NSView?) -> Bool {
        TestMenus.shown(self)
    }

    @MainActor @objc class func test_popUpContextMenu(_ menu: NSMenu, with event: NSEvent, for view: NSView) {
        _ = TestMenus.shown(menu)
    }
}

@MainActor
enum TestMenus {
    static var choice: [String]?
    static var opened: [LayoutMenuItem]?
    static var picked = false

    static func shown(_ menu: NSMenu) -> Bool {
        prepare(menu)
        opened = items(menu)
        guard let choice else { return false }
        self.choice = nil
        guard let (owner, index) = find(choice, in: menu) else { return false }
        owner.performActionForItem(at: index)
        picked = true
        return true
    }

    static func tracking(_ menu: NSMenu) {
        guard menu.supermenu == nil, menu !== NSApp.mainMenu else { return }
        TestHarness.shared.conceal()
        opened = items(menu)
        let found = choice.flatMap { find($0, in: menu) }
        choice = nil
        picked = found != nil
        DispatchQueue.main.async {
            menu.cancelTrackingWithoutAnimation()
            guard let (owner, index) = found else { return }
            DispatchQueue.main.async { owner.performActionForItem(at: index) }
        }
    }

    static func prepare(_ menu: NSMenu) {
        menu.delegate?.menuNeedsUpdate?(menu)
        menu.update()
    }

    static func items(_ menu: NSMenu) -> [LayoutMenuItem] {
        menu.items.filter { !$0.isSeparatorItem && !$0.isHidden }.map { item in
            let children = item.submenu.map { submenu -> [LayoutMenuItem] in
                prepare(submenu)
                return items(submenu)
            }
            return LayoutMenuItem(title: item.title, enabled: item.isEnabled, checked: item.state == .on, children: children, key: key(of: item))
        }
    }

    private static func key(of item: NSMenuItem) -> String? {
        guard !item.keyEquivalent.isEmpty else { return nil }
        let mask = item.keyEquivalentModifierMask
        let modifiers: [(NSEvent.ModifierFlags, String)] = [(.control, "ctrl+"), (.option, "opt+"), (.shift, "shift+"), (.command, "cmd+")]
        return Shortcut.label(modifiers.filter { mask.contains($0.0) }.map(\.1).joined() + item.keyEquivalent)
    }

    private static func find(_ path: [String], in menu: NSMenu) -> (NSMenu, Int)? {
        guard let first = path.first, let index = menu.items.firstIndex(where: { !$0.isSeparatorItem && !$0.isHidden && $0.title == first }) else { return nil }
        guard path.count > 1 else { return menu.items[index].isEnabled ? (menu, index) : nil }
        guard let submenu = menu.items[index].submenu else { return nil }
        prepare(submenu)
        return find(Array(path.dropFirst()), in: submenu)
    }
}

final class TestDraggingInfo: NSObject, NSDraggingInfo {
    let draggingDestinationWindow: NSWindow?
    let draggingLocation: NSPoint
    let draggingPasteboard: NSPasteboard
    let draggingSequenceNumber = Int.random(in: 1...Int(Int32.max))
    var draggingFormation: NSDraggingFormation = .default
    var animatesToDestination = false
    var numberOfValidItemsForDrop: Int
    var springLoadingHighlight: NSSpringLoadingHighlight { .none }
    var draggingSourceOperationMask: NSDragOperation { [.copy, .link, .generic] }
    var draggedImageLocation: NSPoint { draggingLocation }
    var draggedImage: NSImage? { nil }
    var draggingSource: Any? { nil }

    @MainActor
    init(window: NSWindow, location: NSPoint, urls: [URL], activity: String? = nil, part: String? = nil) {
        let pasteboard = NSPasteboard(name: NSPasteboard.Name("clubmate.test.drop.\(UUID().uuidString)"))
        pasteboard.clearContents()
        if let part {
            pasteboard.setData(Data(part.utf8), forType: PartDrag.type)
        } else if let activity {
            pasteboard.setData(Data(activity.utf8), forType: ActivityDrag.type)
        } else {
            pasteboard.writeObjects(urls as [NSURL])
        }
        draggingDestinationWindow = window
        draggingLocation = location
        draggingPasteboard = pasteboard
        numberOfValidItemsForDrop = activity == nil && part == nil ? urls.count : 1
    }

    func slideDraggedImage(to screenPoint: NSPoint) {}

    func resetSpringLoading() {}

    func enumerateDraggingItems(options enumOpts: NSDraggingItemEnumerationOptions = [], for view: NSView?, classes classArray: [AnyClass], searchOptions: [NSPasteboard.ReadingOptionKey: Any] = [:], using block: (NSDraggingItem, Int, UnsafeMutablePointer<ObjCBool>) -> Void) {
        let objects = draggingPasteboard.readObjects(forClasses: classArray, options: searchOptions) ?? []
        var stop: ObjCBool = false
        for (index, object) in objects.enumerated() {
            guard let writer = object as? NSPasteboardWriting else { continue }
            block(NSDraggingItem(pasteboardWriter: writer), index, &stop)
            if stop.boolValue { break }
        }
    }

    func release() {
        draggingPasteboard.releaseGlobally()
    }
}


@MainActor
enum TestScroll {
    private static var installed = false
    private static var next: Int64 = 0x7E57_0000
    private static var pending: [Int64: (window: NSWindow, point: NSPoint)] = [:]
    private static var resolving = false

    static func event(at point: NSPoint, in window: NSWindow, dy: Double, flags: NSEvent.ModifierFlags) -> NSEvent? {
        install()
        guard let cg = CGEvent(scrollWheelEvent2Source: nil, units: .line, wheelCount: 1, wheel1: Int32(dy.rounded()), wheel2: 0, wheel3: 0) else { return nil }
        cg.flags = CGEventFlags(rawValue: UInt64(flags.rawValue))
        next += 1
        cg.setIntegerValueField(.eventSourceUserData, value: next)
        pending[next] = (window, point)
        return NSEvent(cgEvent: cg)
    }

    private static var reached: [(view: NSScrollView, origin: NSPoint, lines: CGFloat)] = []

    static func received(_ view: NSScrollView, _ event: NSEvent) {
        guard target(event) != nil, !reached.contains(where: { $0.view === view }) else { return }
        reached.append((view, view.contentView.bounds.origin, event.scrollingDeltaY))
    }

    static func done() {
        defer {
            reached.removeAll()
            pending.removeAll()
        }
        guard displaysAsleep, !reached.contains(where: { $0.view.contentView.bounds.origin != $0.origin }) else { return }
        for (view, origin, lines) in reached where lines != 0 {
            let clip = view.contentView
            let step = lines * view.verticalLineScroll * ((view.documentView?.isFlipped ?? true) ? -1 : 1)
            let to = clip.constrainBoundsRect(NSRect(origin: NSPoint(x: origin.x, y: origin.y + step), size: clip.bounds.size)).origin
            guard to != origin else { continue }
            clip.scroll(to: to)
            view.reflectScrolledClipView(clip)
            return
        }
    }

    private static var displaysAsleep: Bool {
        var ids = [CGDirectDisplayID](repeating: 0, count: 16)
        var count: UInt32 = 0
        guard CGGetOnlineDisplayList(UInt32(ids.count), &ids, &count) == .success else { return true }
        return ids.prefix(Int(count)).allSatisfy { CGDisplayIsAsleep($0) != 0 }
    }

    static func target(_ event: NSEvent) -> (window: NSWindow, point: NSPoint)? {
        guard !pending.isEmpty, !resolving, event.type == .scrollWheel else { return nil }
        resolving = true
        defer { resolving = false }
        return event.cgEvent.flatMap { pending[$0.getIntegerValueField(.eventSourceUserData)] }
    }

    private static func install() {
        guard !installed else { return }
        installed = true
        for (original, replacement) in [(#selector(getter: NSEvent.window), #selector(NSEvent.test_window)), (#selector(getter: NSEvent.windowNumber), #selector(NSEvent.test_windowNumber)), (#selector(getter: NSEvent.locationInWindow), #selector(NSEvent.test_locationInWindow))] {
            guard let a = class_getInstanceMethod(NSEvent.self, original), let b = class_getInstanceMethod(NSEvent.self, replacement) else {
                fatalError("test input: cannot swizzle \(original)")
            }
            method_exchangeImplementations(a, b)
        }
        guard let a = class_getInstanceMethod(NSScrollView.self, #selector(NSScrollView.scrollWheel(with:))), let b = class_getInstanceMethod(NSScrollView.self, #selector(NSScrollView.test_scrollWheel(with:))) else {
            fatalError("test input: cannot swizzle scrollWheel")
        }
        method_exchangeImplementations(a, b)
    }
}

extension NSScrollView {
    @objc func test_scrollWheel(with event: NSEvent) {
        if Thread.isMainThread {
            nonisolated(unsafe) let view = self
            nonisolated(unsafe) let event = event
            MainActor.assumeIsolated { TestScroll.received(view, event) }
        }
        test_scrollWheel(with: event)
    }
}

extension NSEvent {
    private var scrollTarget: (window: NSWindow, point: NSPoint)? {
        guard Thread.isMainThread else { return nil }
        nonisolated(unsafe) let event = self
        return MainActor.assumeIsolated { TestScroll.target(event) }
    }

    @objc func test_window() -> NSWindow? {
        scrollTarget?.window ?? test_window()
    }

    @objc func test_windowNumber() -> Int {
        scrollTarget?.window.windowNumber ?? test_windowNumber()
    }

    @objc func test_locationInWindow() -> NSPoint {
        scrollTarget?.point ?? test_locationInWindow()
    }
}
