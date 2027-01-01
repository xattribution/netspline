#if os(iOS)
import NetsplineKit
import SwiftUI

/// What a folder has in a wide window of an iPad: columns whose headings sort, the chosen file
/// beside the list, and more of what one can do in the bar.
extension FolderView {
    private static var pad: Bool { UIDevice.current.userInterfaceIdiom == .pad }

    /// Whether there is room for a preview.
    private var roomy: Bool { wide && width >= 700 }
    private var showing: Bool { roomy && beside }
    private var side: Double { min(max(width * 0.42, 320), 640) }
    var columns: Columns? { wide ? Columns(width - (showing ? side : 0), type) : nil }

    func marked(_ e: Entry) -> Bool { Self.pad && (wide || !choosing) && chosen.contains(e.id) }

    /// The list takes the choice back after a tap that did something, but the preview still shows it.
    var listed: Binding<Set<String>> { Binding { chosen } set: { if choosing || !wide || !$0.isEmpty && !hands.clicking { chosen = $0 } } }

    /// A folder opens. A file comes beside the list, or over all where there is no preview.
    func tapped(_ e: Entry) {
        guard showing, !e.dir else { return open(e) }
        chosen = [e.id]
    }

    func tell() { if Self.pad { desk.picked = Picked(device: spot.device, entries: picked, folder: spot) } }

    @ViewBuilder var wideBody: some View {
        if Self.pad {
            HStack(spacing: 0) {
                narrowBody.frame(maxWidth: .infinity, maxHeight: .infinity)
                if showing {
                    Divider().ignoresSafeArea(edges: .bottom)
                    Beside(picked: Picked(device: spot.device, entries: picked, folder: spot, weight: (now?.entries ?? []).reduce(turn) { $0 + $1.size + 1 })) { e in desk.open(model, spot.device, e, among: entries) }
                        .frame(width: side)
                }
            }
            .onGeometryChange(for: Double.self) { $0.size.width } action: { width = $0 }
        } else { narrowBody }
    }

    /// The list with the headings over it and the number of things under it.
    @ViewBuilder var headed: some View {
        if !Self.pad { list } else { list
            .safeAreaBar(edge: .top, spacing: 0) { if !grid, let columns, !entries.isEmpty { ColumnHeads(columns: columns, sort: sort, up: up(sort), order: order).padding(.leading, choosing ? 33 : 0) } }
            .safeAreaBar(edge: .bottom, spacing: 0) { if wide, !choosing, !entries.isEmpty { Text(count(entries.count, "item")).font(.footnote.weight(.semibold)).padding(.vertical, 8).frame(maxWidth: .infinity) } }
        }
    }

    /// Names begin with A, but dates with the last and sizes with the largest.
    private func up(_ s: Sort) -> Bool { [.name, .kind].contains(s) != turned }

    private func order(_ s: Sort) { if s == sort { turned.toggle() } else { (sort, turned) = (s, false) } }

    @ToolbarContentBuilder var wideTools: some ToolbarContent {
        if choosing {
            ToolbarItem(placement: .topBarLeading) {
                Button(chosen.count == entries.count ? "Deselect All" : "Select All") { chosen = chosen.count == entries.count ? [] : Set(entries.map(\.id)) }
            }
            ToolbarItem(placement: .confirmationAction) { Button("Done", systemImage: "checkmark", role: .confirm) { (choosing, chosen) = (false, []) }.tint(Color(.main)) }
            ToolbarItemGroup(placement: .bottomBar) {
                let es = picked
                Spacer()
                Button("Share") { desk.export(model, spot.device, es) }.disabled(es.isEmpty)
                Button("Copy") { desk.sheet = .copy(spot.device, es) }.disabled(es.isEmpty)
                Button("Move") { desk.sheet = .move(spot.device, es) }.disabled(es.isEmpty || !writable)
                Button("Delete") { delete(es) }.disabled(es.isEmpty || !writable)
                Spacer()
            }
        } else {
            ToolbarItem { Button("Select") { (choosing, chosen) = (true, []) }.disabled(entries.isEmpty) }
            ToolbarSpacer(.fixed)
            ToolbarItemGroup {
                newMenu
                Menu("View", systemImage: grid ? "square.grid.2x2" : "list.bullet") {
                    Picker("View", selection: $grid) {
                        Label("Icons", systemImage: "square.grid.2x2").tag(true)
                        Label("List", systemImage: "list.bullet").tag(false)
                    }
                    .pickerStyle(.inline).labelsHidden()
                    Section("Sort By") {
                        ForEach(Sort.allCases, id: \.self) { s in
                            Toggle(isOn: Binding { sort == s } set: { _ in order(s) }) {
                                if sort == s { Label(s.rawValue, systemImage: up(s) ? "chevron.up" : "chevron.down") } else { Text(s.rawValue) }
                            }
                        }
                    }
                }
            }
            if roomy {
                ToolbarSpacer(.fixed)
                ToolbarItem { Button("Preview", systemImage: "sidebar.trailing") { withAnimation { beside.toggle() } } }
            }
            ToolbarTitleMenu {
                Section {
                    ForEach(above, id: \.self) { s in
                        Button(model.title(s), systemImage: s.path.isEmpty ? model.device(s.device)?.symbol ?? "folder" : "folder") { desk.up(s) }
                    }
                }
                if spot.path.isEmpty { Button("Details", systemImage: "info.circle") { go(.device(spot.device)) } } else if links {
                    Button("Share Link", systemImage: "link") { desk.sheet = .share(spot.device, Entry(path: spot.path, dir: true, mtime: .now)) }
                }
            }
        }
    }

    /// The folders this one is in, the nearest first, and the device.
    private var above: [Spot] {
        var all: [Spot] = [], s = spot
        while !s.path.isEmpty {
            s = s.above
            all.append(s)
        }
        return all
    }
}

/// A tap on a heading sorts by it, and another one turns the order around.
struct ColumnHeads: View {
    let columns: Columns
    let sort: FolderView.Sort
    let up: Bool
    let order: (FolderView.Sort) -> Void
    @ScaledMetric private var picture = 40.0

    var body: some View {
        HStack(spacing: 12) {
            head(.name, "Name").frame(maxWidth: .infinity, alignment: .leading).padding(.leading, picture + 12)
            head(.date, columns.all ? "Date Modified" : "Date").modifier(Cells(which: .date, columns: columns))
            head(.size, "Size").modifier(Cells(which: .size, columns: columns))
            if columns.all { head(.kind, "Kind").padding(.leading, 12).modifier(Cells(which: .kind, columns: columns)) }
        }
        .font(.subheadline.weight(.semibold))
        .lineLimit(1)
        .padding(.horizontal, 20)
        .padding(.vertical, 4)
    }

    private func head(_ s: FolderView.Sort, _ title: String) -> some View {
        Button { order(s) } label: {
            HStack(spacing: 4) {
                Text(title)
                if s == sort { Image(systemName: up ? "chevron.up" : "chevron.down").font(.caption2.weight(.bold)) }
            }
            .frame(minHeight: 32)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .foregroundStyle(s == sort ? AnyShapeStyle(.tint) : AnyShapeStyle(.secondary))
        .hoverEffect()
        .accessibilityAddTraits(s == sort ? .isSelected : [])
        .accessibilityValue(s == sort ? up ? "Ascending" : "Descending" : "")
    }
}

/// What is to know about a file, next to it.
struct Telling: ViewModifier {
    let device: String
    let entry: Entry
    @Binding var told: String?
    @ScaledMetric private var across = 360.0
    @ScaledMetric private var high = 500.0
    func body(content: Content) -> some View {
        content.popover(isPresented: Binding { told == entry.id } set: { if !$0, told == entry.id { told = nil } }) {
            InfoSheet(device: device, entry: entry, popped: true).frame(minWidth: min(across, 520), minHeight: min(high, 720))
                .presentationBackground(Color(.systemGroupedBackground)) // over a photo, blue on glass can't be read
        }
    }
}
#endif
