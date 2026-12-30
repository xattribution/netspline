import NetsplineKit
import SwiftUI

/// What stands beside the names of a list, as far as there is room.
struct Columns: Equatable {
    /// With room for all of them and the time of day.
    let all: Bool
    init?(_ width: Double, _ type: DynamicTypeSize) {
        guard width >= 480, !type.isAccessibilitySize else { return nil }
        all = width >= 680
    }
}

/// The widths of the columns, the same for headings and rows.
struct Cells: ViewModifier {
    enum Which { case date, size, kind }
    let which: Which
    let columns: Columns
    @ScaledMetric(relativeTo: .subheadline) private var one = 1.0
    func body(content: Content) -> some View {
        switch which {
        case .date: content.frame(width: (columns.all ? 190 : 100) * one, alignment: .leading)
        case .size: content.frame(width: 76 * one, alignment: .trailing)
        case .kind: content.frame(width: 120 * one, alignment: .leading)
        }
    }
}

struct ColumnRow: View {
    @Environment(\.model) private var model
    let device: String
    let entry: Entry
    let columns: Columns
    let marked: Bool

    var body: some View {
        HStack(spacing: 6) {
            Text(entry.name).lineLimit(2).truncationMode(.middle).foregroundStyle(marked ? AnyShapeStyle(.white) : AnyShapeStyle(.primary))
            if model.links(device, entry) > 0 { Image(systemName: "link").font(.footnote).foregroundStyle(second).accessibilityLabel("Has a link") }
            Spacer(minLength: 0)
            Coming(device: device, entry: entry)
        }
        Group {
            Text(columns.all ? entry.mtime.plain.capped : entry.mtime.day).modifier(Cells(which: .date, columns: columns))
            Text(entry.dir ? "" : entry.size.bytes).monospacedDigit().modifier(Cells(which: .size, columns: columns))
            if columns.all { Text(entry.word).padding(.leading, 12).modifier(Cells(which: .kind, columns: columns)) }
        }
        .font(.subheadline).foregroundStyle(second).lineLimit(1)
    }

    private var second: AnyShapeStyle { marked ? AnyShapeStyle(.white.opacity(0.9)) : AnyShapeStyle(.secondary) }
}
