#if os(iOS)
    import ModelIO
    import SceneKit
    import SceneKit.ModelIO

    /// Makes of an STL or OBJ what the system's viewer for models takes, which one can turn with a finger.
    nonisolated enum Model3D {
        static func write(_ u: URL, to: URL) -> Bool {
            guard (try? u.resourceValues(forKeys: [.fileSizeKey]))?.fileSize ?? .max < 200 << 20 else { return false }
            let a = MDLAsset(url: u)
            guard a.count > 0, case let b = a.boundingBox, case let d = b.maxBounds - b.minBounds, case let side = max(d.x, d.y, d.z), side > 0, side.isFinite else { return false }
            let s = SCNScene(mdlAsset: a), gray = SCNMaterial()
            (gray.diffuse.contents, gray.lightingModel, gray.isDoubleSided) = (UIColor(white: 0.75, alpha: 1), .physicallyBased, true)
            let all = SCNNode()
            for n in s.rootNode.childNodes { all.addChildNode(n) }
            all.enumerateHierarchy { n, _ in n.geometry?.materials = [gray] }
            // about 20 cm, standing up, as printers have it
            all.scale = SCNVector3(0.2 / side, 0.2 / side, 0.2 / side)
            if u.pathExtension.lowercased() == "stl" { all.eulerAngles.x = -.pi / 2 }
            let out = SCNScene()
            out.rootNode.addChildNode(all)
            return out.write(to: to, options: nil, delegate: nil, progressHandler: nil)
        }
    }
#endif
