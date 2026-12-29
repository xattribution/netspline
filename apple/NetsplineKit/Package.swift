// swift-tools-version: 6.2
import PackageDescription

// NetsplineKit is what the screens use: the calls, what they answer, and on the Mac the
// program next to the app. NetsplineInside is the same program within the app, for iPhone
// and iPad; its library comes from ../build-go.sh. NetsplineFiles is the location in Finder: the
// extension that answers the system, and what the Mac app needs to talk to it.
let package = Package(
    name: "NetsplineKit",
    platforms: [.iOS(.v26), .macOS(.v26)],
    products: [
        .library(name: "NetsplineKit", targets: ["NetsplineKit"]),
        .library(name: "NetsplineInside", targets: ["NetsplineInside"]),
        .library(name: "NetsplineFiles", targets: ["NetsplineFiles"]),
    ],
    targets: [
        .target(name: "NetsplineKit"),
        .binaryTarget(name: "NetsplineGo", path: "Go/NetsplineGo.xcframework"),
        .target(name: "NetsplineInside", dependencies: ["NetsplineKit", "NetsplineGo"], linkerSettings: [
            .linkedFramework("CoreFoundation"), .linkedFramework("Security"), .linkedLibrary("resolv"),
        ]),
        .target(name: "NetsplineFiles"),
        .testTarget(name: "NetsplineFilesTests", dependencies: ["NetsplineFiles"]),
        .testTarget(name: "NetsplineKitTests", dependencies: ["NetsplineKit", "NetsplineInside"]),
    ]
)
