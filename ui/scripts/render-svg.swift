// Renders an SVG to a square PNG with a transparent background:
//   swift render-svg.swift <in.svg> <size> <out.png>
// Quick Look's thumbnails, used before, are opaque white outside the shape.
import AppKit

let args = CommandLine.arguments
guard args.count == 4, let size = Int(args[2]), size > 0,
      let image = NSImage(contentsOfFile: args[1]) else {
    fputs("usage: render-svg.swift <in.svg> <size> <out.png>\n", stderr)
    exit(2)
}
let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: size, pixelsHigh: size,
                           bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                           colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
rep.size = NSSize(width: size, height: size)
NSGraphicsContext.saveGraphicsState()
NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
NSGraphicsContext.current?.imageInterpolation = .high
image.draw(in: NSRect(x: 0, y: 0, width: size, height: size))
NSGraphicsContext.restoreGraphicsState()
guard let png = rep.representation(using: .png, properties: [:]),
      (try? png.write(to: URL(fileURLWithPath: args[3]))) != nil else {
    fputs("cannot write \(args[3])\n", stderr)
    exit(1)
}
