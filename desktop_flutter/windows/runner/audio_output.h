#ifndef RUNNER_AUDIO_OUTPUT_H_
#define RUNNER_AUDIO_OUTPUT_H_

#include <windows.h>
#include <mmsystem.h>

#include <cstdint>
#include <deque>
#include <vector>

// Plays the realtime model's spoken replies: mono PCM16 chunks queued back to
// back on the default waveOut device. Stand-in for the Web Audio playback
// queue in desktop/src/renderer/live/liveController.ts. Main thread only.
class AudioOutput {
 public:
  AudioOutput() = default;
  ~AudioOutput();

  AudioOutput(const AudioOutput&) = delete;
  AudioOutput& operator=(const AudioOutput&) = delete;

  // Queues `pcm` (little-endian 16-bit mono) at `sample_rate` Hz after what is
  // already playing. A new sample rate restarts the device.
  bool Play(const std::vector<uint8_t>& pcm, int sample_rate);

  // Drops everything queued and closes the device.
  void Stop();

 private:
  struct Buffer {
    WAVEHDR header{};
    std::vector<uint8_t> data;
  };

  bool Open(int sample_rate);
  // Frees buffers the device has finished with.
  void Reclaim();

  HWAVEOUT device_ = nullptr;
  int sample_rate_ = 0;
  std::deque<Buffer*> queue_;
};

#endif  // RUNNER_AUDIO_OUTPUT_H_
