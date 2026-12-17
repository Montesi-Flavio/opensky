#include "audio_output.h"

AudioOutput::~AudioOutput() {
  Stop();
}

bool AudioOutput::Open(int sample_rate) {
  WAVEFORMATEX format{};
  format.wFormatTag = WAVE_FORMAT_PCM;
  format.nChannels = 1;
  format.nSamplesPerSec = static_cast<DWORD>(sample_rate);
  format.wBitsPerSample = 16;
  format.nBlockAlign = static_cast<WORD>(format.nChannels * format.wBitsPerSample / 8);
  format.nAvgBytesPerSec = format.nSamplesPerSec * format.nBlockAlign;
  if (waveOutOpen(&device_, WAVE_MAPPER, &format, 0, 0, CALLBACK_NULL) != MMSYSERR_NOERROR) {
    device_ = nullptr;
    return false;
  }
  sample_rate_ = sample_rate;
  return true;
}

void AudioOutput::Reclaim() {
  while (!queue_.empty() && (queue_.front()->header.dwFlags & WHDR_DONE) != 0) {
    Buffer* buffer = queue_.front();
    queue_.pop_front();
    waveOutUnprepareHeader(device_, &buffer->header, sizeof(WAVEHDR));
    delete buffer;
  }
}

bool AudioOutput::Play(const std::vector<uint8_t>& pcm, int sample_rate) {
  const size_t length = pcm.size() - pcm.size() % 2;
  if (length == 0 || sample_rate <= 0) {
    return false;
  }
  if (device_ && sample_rate != sample_rate_) {
    Stop();
  }
  if (!device_ && !Open(sample_rate)) {
    return false;
  }
  Reclaim();

  auto* buffer = new Buffer();
  buffer->data.assign(pcm.begin(), pcm.begin() + length);
  buffer->header.lpData = reinterpret_cast<LPSTR>(buffer->data.data());
  buffer->header.dwBufferLength = static_cast<DWORD>(buffer->data.size());
  if (waveOutPrepareHeader(device_, &buffer->header, sizeof(WAVEHDR)) != MMSYSERR_NOERROR) {
    delete buffer;
    return false;
  }
  if (waveOutWrite(device_, &buffer->header, sizeof(WAVEHDR)) != MMSYSERR_NOERROR) {
    waveOutUnprepareHeader(device_, &buffer->header, sizeof(WAVEHDR));
    delete buffer;
    return false;
  }
  queue_.push_back(buffer);
  return true;
}

void AudioOutput::Stop() {
  if (!device_) {
    return;
  }
  // Marks every queued buffer done so they can be unprepared.
  waveOutReset(device_);
  for (Buffer* buffer : queue_) {
    waveOutUnprepareHeader(device_, &buffer->header, sizeof(WAVEHDR));
    delete buffer;
  }
  queue_.clear();
  waveOutClose(device_);
  device_ = nullptr;
  sample_rate_ = 0;
}
