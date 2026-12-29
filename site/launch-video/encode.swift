// Encodes a folder of numbered JPEG frames into an H.264 MP4 at 30fps with
// macOS's AVFoundation, so no ffmpeg is needed.
//   swift encode.swift <frames dir> <out.mp4>
import AVFoundation
import CoreGraphics
import Foundation
import ImageIO

let args = CommandLine.arguments
guard args.count == 3 else { print("usage: swift encode.swift <frames dir> <out.mp4>"); exit(2) }
let dir = URL(fileURLWithPath: args[1])
let outURL = URL(fileURLWithPath: args[2])
let files = try FileManager.default.contentsOfDirectory(at: dir, includingPropertiesForKeys: nil)
  .filter { $0.pathExtension == "jpg" }.sorted { $0.lastPathComponent < $1.lastPathComponent }
guard !files.isEmpty else { print("no frames in \(dir.path)"); exit(1) }

let width = 1920, height = 1080, fps: Int32 = 30
guard outURL.pathExtension.lowercased() == "mp4" else { print("expected an MP4 output"); exit(2) }
if unlink(outURL.path) != 0 && errno != ENOENT { perror("remove old MP4"); exit(1) }
let writer = try AVAssetWriter(outputURL: outURL, fileType: .mp4)
let input = AVAssetWriterInput(mediaType: .video, outputSettings: [
  AVVideoCodecKey: AVVideoCodecType.h264,
  AVVideoWidthKey: width,
  AVVideoHeightKey: height,
  AVVideoCompressionPropertiesKey: [
    AVVideoAverageBitRateKey: 12_000_000,
    AVVideoProfileLevelKey: AVVideoProfileLevelH264HighAutoLevel,
    AVVideoMaxKeyFrameIntervalKey: 60,
  ],
])
input.expectsMediaDataInRealTime = false
let adaptor = AVAssetWriterInputPixelBufferAdaptor(assetWriterInput: input, sourcePixelBufferAttributes: [
  kCVPixelBufferPixelFormatTypeKey as String: kCVPixelFormatType_32ARGB,
  kCVPixelBufferWidthKey as String: width,
  kCVPixelBufferHeightKey as String: height,
])
guard writer.canAdd(input) else { print("unsupported video settings"); exit(1) }
writer.add(input)
guard writer.startWriting() else { print(writer.error?.localizedDescription ?? "cannot start video writer"); exit(1) }
writer.startSession(atSourceTime: .zero)

for (i, file) in files.enumerated() {
  guard let src = CGImageSourceCreateWithURL(file as CFURL, nil),
        let image = CGImageSourceCreateImageAtIndex(src, 0, nil) else { print("cannot read \(file.path)"); exit(1) }
  let deadline = DispatchTime.now() + .seconds(60)
  while !input.isReadyForMoreMediaData {
    guard writer.status == .writing, DispatchTime.now() < deadline else {
      print(writer.error?.localizedDescription ?? "video writer stalled"); exit(1)
    }
    Thread.sleep(forTimeInterval: 0.005)
  }
  var buffer: CVPixelBuffer?
  guard let pool = adaptor.pixelBufferPool else { print("no pixel buffer pool"); exit(1) }
  CVPixelBufferPoolCreatePixelBuffer(nil, pool, &buffer)
  guard let px = buffer else { print("no pixel buffer"); exit(1) }
  CVPixelBufferLockBaseAddress(px, [])
  let ctx = CGContext(data: CVPixelBufferGetBaseAddress(px), width: width, height: height, bitsPerComponent: 8,
                      bytesPerRow: CVPixelBufferGetBytesPerRow(px), space: CGColorSpaceCreateDeviceRGB(),
                      bitmapInfo: CGImageAlphaInfo.noneSkipFirst.rawValue)!
  ctx.draw(image, in: CGRect(x: 0, y: 0, width: width, height: height))
  CVPixelBufferUnlockBaseAddress(px, [])
  guard adaptor.append(px, withPresentationTime: CMTime(value: CMTimeValue(i), timescale: fps)) else {
    print(writer.error?.localizedDescription ?? "cannot append video frame"); exit(1)
  }
}
input.markAsFinished()
let done = DispatchSemaphore(value: 0)
writer.finishWriting { done.signal() }
guard done.wait(timeout: .now() + .seconds(120)) == .success else { print("video writer did not finish"); exit(1) }
if writer.status != .completed { print("encode failed: \(writer.error?.localizedDescription ?? "unknown")"); exit(1) }
print("wrote \(outURL.path): \(files.count) frames, \(Double(files.count) / Double(fps))s")
