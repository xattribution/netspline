#if os(macOS)
    import FileProvider
    import Foundation
    @testable import NetsplineFiles
    import Testing
    import UniformTypeIdentifiers

    @Suite struct FilesTests {
        private func row(_ name: String, dir: Bool = false, ro: Bool = false, fixed: Bool = false) -> Row {
            var r = Row(id: "7", parent: "3", name: name)
            (r.dir, r.ro, r.fixed, r.size, r.mtime, r.version, r.meta) = (dir, ro, fixed, dir ? 0 : 5, 1_700_000_000_123, dir ? "" : "5.1700000000123", "m")
            return r
        }

        @Test func whatTheSystemSees() {
            let f = FileItem(row("Report.PDF"))
            #expect(f.itemIdentifier.rawValue == "7" && f.parentItemIdentifier.rawValue == "3" && f.filename == "Report.PDF")
            #expect(f.contentType == .pdf && f.documentSize == 5)
            #expect(abs(f.contentModificationDate!.timeIntervalSince1970 - 1_700_000_000.123) < 0.0005)
            #expect(f.capabilities.isSuperset(of: [.allowsWriting, .allowsDeleting, .allowsRenaming, .allowsReparenting]))
            #expect(f.stamp == 1_700_000_000_123)
            #expect(FileItem(row("LICENSE")).contentType == .data)
            #expect(FileItem(row("odd.zzyzx")).contentType.conforms(to: .data))
            #expect(FileItem(row("Things", dir: true)).contentType == .folder)
            #expect(FileItem(row("v1.2", dir: true)).contentType == .folder)
            #expect(FileItem(row("Some.app", dir: true)).contentType == .folder)
            #expect(FileItem(.top).itemIdentifier == .rootContainer && FileItem(.top).parentItemIdentifier == .rootContainer)
        }

        @Test func whatCantBeChanged() {
            let device = FileItem(row("Studio", dir: true, ro: true, fixed: true)), shared = FileItem(row("Drawings", dir: true, fixed: true)), locked = FileItem(row("a.txt", ro: true))
            #expect(device.capabilities == [.allowsReading, .removable])
            #expect(shared.capabilities == [.allowsReading, .allowsAddingSubItems, .removable])
            #expect(locked.capabilities == [.allowsReading, .removable] && !locked.fileSystemFlags.contains(.userWritable))
            #expect(shared.fileSystemFlags.contains(.userWritable))
            var d = device.row
            d.device = true
            #expect(FileItem(d).capabilities == [.allowsReading, .removable] && FileItem(d).fileSystemFlags.contains(.userWritable))
        }

        @Test func versions() {
            let a = FileItem(row("a.txt")).itemVersion
            var r = row("a.txt")
            r.meta = "other"
            #expect(FileItem(r).itemVersion.contentVersion == a.contentVersion && FileItem(r).itemVersion.metadataVersion != a.metadataVersion)
            r.version = "6.1"
            #expect(FileItem(r).itemVersion.contentVersion != a.contentVersion)
            r.name = String(repeating: "long ", count: 50)
            r.meta = r.name
            #expect(FileItem(r).itemVersion.metadataVersion.count <= 128)
        }

        @Test func tagsAndTheLikeStay() throws {
            var r = row("a.txt"), e = Extra()
            #expect(e.text == "")
            e.tags = Data("red".utf8)
            e.attributes = ["com.example": Data([1, 2])]
            e.flags = NSFileProviderFileSystemFlags([.userReadable, .userWritable, .userExecutable]).rawValue
            e.created = 1000
            r.extra = e.text
            let i = FileItem(r)
            #expect(i.tagData == e.tags && i.extendedAttributes == e.attributes && i.fileSystemFlags.contains(.userExecutable))
            #expect(i.creationDate == Date(timeIntervalSinceReferenceDate: 1000))
            var again = Extra()
            again.take(i, Extra.fields)
            again.used = nil
            #expect(i.contentPolicy == .inherited)
            e.keep = nil
            #expect(again == e)
            again.take(FileItem(row("a.txt")), .tagData)
            #expect(again.tags == nil && again.attributes == e.attributes)
        }

        @Test func errors() {
            func code(_ c: String) -> (String, Int) {
                let e = Fault("Said so.", c).error(item: .init("7"), parent: .init("3"))
                return (e.domain, e.code)
            }
            let files = NSFileProviderErrorDomain
            #expect(code("offline") == (files, NSFileProviderError.serverUnreachable.rawValue))
            #expect(code("away") == (files, NSFileProviderError.serverUnreachable.rawValue))
            #expect(code("missing") == (files, NSFileProviderError.noSuchItem.rawValue))
            #expect(code("noparent") == (files, NSFileProviderError.noSuchItem.rawValue))
            #expect(code("readonly") == (files, NSFileProviderError.cannotSynchronize.rawValue))
            #expect(code("space") == (files, NSFileProviderError.insufficientQuota.rawValue))
            #expect(code("junk") == (files, NSFileProviderError.excludedFromSync.rawValue))
            #expect(code("expired") == (files, NSFileProviderError.syncAnchorExpired.rawValue))
            #expect(code("full") == (files, NSFileProviderError.directoryNotEmpty.rawValue))
            #expect(code("canceled") == (NSCocoaErrorDomain, NSUserCancelledError))
            #expect(code("denied") == (NSCocoaErrorDomain, NSFileReadNoPermissionError))
            #expect(code("whatever is new") == (NSCocoaErrorDomain, NSXPCConnectionReplyInvalid)) // tried again
            #expect(Fault("Said so.", "offline").error().localizedDescription == "Said so.")
            #expect(Fault.of(URLError(.cannotConnectToHost)).code == "away" && Fault.of(CancellationError()).code == "canceled" && Fault.of(URLError(.badURL)).code == "again")
        }

        @Test func whoMayTalk() {
            var r: SecRequirement?
            #expect(SecRequirementCreateWithString(Team.text("0A1B2C3D4E", "com.netspline.desktop.files") as CFString, [], &r) == errSecSuccess && r != nil)
            #expect(Team.requirement("com.netspline.desktop") == nil) // a build without a team, like this one
        }

        @Test func nobodyThere() async throws {
            await #expect(throws: Fault.away) { let _: Row = try await Line { nil }.get("item") }
            await #expect(throws: (any Error).self) { let _: Row = try await Line { Access(address: URL(string: "http://127.0.0.1:1/")!, secret: "x", pin: "") }.get("item") }
        }
    }
#endif
