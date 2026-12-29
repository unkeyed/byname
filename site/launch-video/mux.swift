// Adds a soundtrack to the encoded video: copies the H.264 video as is and
// encodes the WAV to AAC, with macOS's AVFoundation.
//   swift mux.swift <video.mp4> <audio.wav> <out.mp4>
import AVFoundation
import Foundation

let a = CommandLine.arguments
guard a.count == 4 else { print("usage: swift mux.swift <video.mp4> <audio.wav> <out.mp4>"); exit(2) }
let videoAsset = AVURLAsset(url: URL(fileURLWithPath: a[1]))
let audioAsset = AVURLAsset(url: URL(fileURLWithPath: a[2]))
let outURL = URL(fileURLWithPath: a[3])
guard outURL.pathExtension.lowercased() == "mp4",
      ![videoAsset.url, audioAsset.url].contains(where: { $0.resolvingSymlinksInPath() == outURL.resolvingSymlinksInPath() })
else { print("choose a separate MP4 output"); exit(2) }
if unlink(outURL.path) != 0 && errno != ENOENT { perror("remove old MP4"); exit(1) }

func run() async throws {
  guard let vTrack = try await videoAsset.loadTracks(withMediaType: .video).first,
        let aTrack = try await audioAsset.loadTracks(withMediaType: .audio).first else {
    print("missing input track"); exit(1)
  }
  let duration = try await videoAsset.load(.duration)
  guard let vFormat = try await vTrack.load(.formatDescriptions).first else { print("missing video format"); exit(1) }

  let vReader = try AVAssetReader(asset: videoAsset)
  let vOut = AVAssetReaderTrackOutput(track: vTrack, outputSettings: nil)
  vReader.add(vOut)
  let aReader = try AVAssetReader(asset: audioAsset)
  aReader.timeRange = CMTimeRange(start: .zero, duration: duration)
  let aOut = AVAssetReaderTrackOutput(track: aTrack, outputSettings: [AVFormatIDKey: kAudioFormatLinearPCM])
  aReader.add(aOut)

  let writer = try AVAssetWriter(outputURL: outURL, fileType: .mp4)
  let vIn = AVAssetWriterInput(mediaType: .video, outputSettings: nil, sourceFormatHint: vFormat)
  let aIn = AVAssetWriterInput(mediaType: .audio, outputSettings: [
    AVFormatIDKey: kAudioFormatMPEG4AAC, AVSampleRateKey: 48000, AVNumberOfChannelsKey: 2, AVEncoderBitRateKey: 256_000,
  ])
  vIn.expectsMediaDataInRealTime = false
  aIn.expectsMediaDataInRealTime = false
  guard writer.canAdd(vIn) else { print("unsupported video track"); exit(1) }
  writer.add(vIn)
  guard writer.canAdd(aIn) else { print("unsupported audio track"); exit(1) }
  writer.add(aIn)
  for reader in [vReader, aReader] {
    guard reader.startReading() else { throw reader.error ?? NSError(domain: "reader", code: 1) }
  }
  guard writer.startWriting() else { throw writer.error ?? NSError(domain: "writer", code: 1) }
  writer.startSession(atSourceTime: .zero)

  let group = DispatchGroup()
  for (input, output, reader, name) in [(vIn, vOut, vReader, "video"), (aIn, aOut, aReader, "audio")] {
    group.enter()
    input.requestMediaDataWhenReady(on: DispatchQueue(label: name)) {
      while input.isReadyForMoreMediaData {
        guard let sample = output.copyNextSampleBuffer() else {
          guard reader.status == .completed else { print(reader.error?.localizedDescription ?? "track read failed"); exit(1) }
          input.markAsFinished()
          group.leave()
          return
        }
        guard input.append(sample) else { print(writer.error?.localizedDescription ?? "track append failed"); exit(1) }
      }
    }
  }
  while group.wait(timeout: .now() + .seconds(1)) == .timedOut {
    guard writer.status == .writing else { throw writer.error ?? NSError(domain: "writer", code: 2) }
  }
  await writer.finishWriting()
  if writer.status != .completed { throw writer.error ?? NSError(domain: "mux", code: 1) }
  print("wrote \(outURL.path)")
}

let done = DispatchSemaphore(value: 0)
Task { do { try await run() } catch { print("mux failed: \(error)"); exit(1) }; done.signal() }
guard done.wait(timeout: .now() + .seconds(600)) == .success else { print("mux timed out"); exit(1) }
