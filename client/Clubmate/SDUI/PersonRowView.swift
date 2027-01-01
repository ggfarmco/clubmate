import AppKit
import SwiftUI

import ClubmateKit

/// A person of a list with a line for each of their devices.
struct PersonRow: View {
    let item: SDUIItem
    let ruled: Bool
    let selected: Bool
    let active: Bool
    let cursor: Bool
    /// Some line of the list has a chevron, so each state ends before it.
    let chevrons: Bool
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme
    @Environment(\.rowText) private var inset

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xs) {
            HStack(spacing: theme.spacing.m) {
                Image(systemName: SymbolName.resolve(item.icon ?? "person"))
                    .foregroundStyle(theme.muted)
                    .frame(width: PersonLine.icon)
                TrailingOrBelow(head: {
                    VStack(alignment: .leading, spacing: 0) {
                        Text(item.label)
                            .font(theme.ui)
                            .foregroundStyle(theme.foreground)
                            .fixedSize(horizontal: false, vertical: true)
                        if let caption = item.caption {
                            Text(caption)
                                .font(theme.uiSmall)
                                .foregroundStyle(theme.muted)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                }, tail: {
                    if item.devices.isEmpty, let detail = item.detail {
                        PersonState(text: detail, dot: item.dot != nil ? true : nil)
                            .padding(.trailing, chevrons ? PersonLine.chevron + theme.spacing.m : 0)
                    }
                })
            }
            ForEach(item.devices) { PersonLine(device: $0, chevrons: chevrons) }
                .padding(.leading, PersonLine.icon + theme.spacing.m)
        }
        .padding(.horizontal, inset)
        .padding(.vertical, theme.spacing.s)
        .frame(maxWidth: .infinity, alignment: .leading)
        .modifier(RowChrome(selected: selected, active: active, cursor: cursor, hovering: item.disabled ? .constant(false) : $hovering, action: action))
        .overlay(alignment: .top) {
            if ruled { theme.border.frame(height: 1).padding(.horizontal, inset) }
        }
        .testRow(item.id, label: item.label, selected: selected, focused: cursor, hovered: hovering)
    }
}

private struct PersonLine: View {
    static let icon: CGFloat = 14
    static let chevron: CGFloat = 8

    let device: SDUIItemDevice
    let chevrons: Bool

    @State private var hovering = false
    @State private var keyboardFocus = false
    @FocusState private var focused: Bool
    @Environment(\.openConnections) private var openConnections
    @Environment(\.theme) private var theme

    var body: some View {
        if device.opensConnections, let openConnections {
            let open = { openConnections(device.host == nil ? device.id : nil) }
            Button(action: open) {
                line(opens: true)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .background { if hovering { RoundedRectangle(cornerRadius: theme.radius.s).fill(theme.hover).padding(.horizontal, -theme.spacing.s) } }
            .overlay {
                if keyboardFocus, focused {
                    RoundedRectangle(cornerRadius: theme.radius.s).stroke(theme.accent, lineWidth: theme.focusRing).padding(.horizontal, -theme.spacing.s)
                }
            }
            .focusable(interactions: .activate)
            .focusEffectDisabled()
            .focused($focused)
            .onChange(of: focused) { _, now in
                keyboardFocus = now && !ButtonNodeView.mouseEvents.contains(NSApp.currentEvent?.type ?? .keyDown)
            }
            .onKeyPress(keys: [.space, .return]) { _ in
                open()
                return .handled
            }
            .onHover { hovering = $0 }
            .help("Open \(device.label) in Connections")
        } else {
            line(opens: false)
        }
    }

    private func line(opens: Bool) -> some View {
        TimelineView(.everyMinute) { context in
            let state = device.host != nil && opens ? "This Mac" : device.presence(now: context.date)
            TrailingOrBelow(indent: Self.icon + theme.spacing.m, head: {
                HStack(spacing: theme.spacing.m) {
                    Image(systemName: SymbolName.resolve(device.icon))
                        .foregroundStyle(theme.muted)
                        .frame(width: Self.icon)
                    Text(device.label)
                        .font(theme.ui)
                        .foregroundStyle(theme.text2)
                        .lineLimit(1)
                        .truncationMode(.label)
                        .help(device.label)
                }
            }, tail: {
                HStack(spacing: theme.spacing.m) {
                    PersonState(text: state, dot: device.host == nil ? device.connected : nil)
                    if chevrons {
                        Image(systemName: "chevron.right")
                            .font(theme.glyph)
                            .foregroundStyle(theme.muted)
                            .frame(width: Self.chevron)
                            .opacity(opens ? 1 : 0)
                    }
                }
            })
            .frame(minHeight: theme.rowHeight)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel("\(device.label), \(state)")
            .testNode("device/" + device.id, role: opens ? "button" : "text", label: "\(device.label) · \(state)")
        }
    }
}

private struct PersonState: View {
    let text: String
    /// Whether the line is up; nil has no dot.
    let dot: Bool?

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.s) {
            if let dot {
                Circle()
                    .fill(dot ? theme.successInk : theme.muted)
                    .frame(width: 6, height: 6)
            }
            Text(text)
                .font(theme.uiSmall)
                .foregroundStyle(dot == true ? theme.successInk : theme.muted)
                .lineLimit(1)
        }
    }
}

extension EnvironmentValues {
    /// Opens the page Connections at a device of the owner, or at its top. It is there only for a workspace of this Mac.
    @Entry var openConnections: (@MainActor (_ device: String?) -> Void)?
}
