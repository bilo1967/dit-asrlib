class PCMSource extends AudioWorkletProcessor {
  constructor() {
    super();
    this.frame = new ArrayBuffer(Math.round(sampleRate * 0.04) * 4);
    this.view = new DataView(this.frame);
    this.offset = 0;
    this.active = true;
    this.port.onmessage = ({ data }) => {
      if (data === "flush") {
        this.active = false;
        this.emit();
        this.port.postMessage("flushed");
      }
    };
  }

  emit() {
    if (!this.offset) return;
    const frame = this.frame.slice(0, this.offset);
    this.port.postMessage(frame, [frame]);
    this.offset = 0;
  }

  process(inputs) {
    const channels = inputs[0];
    if (!this.active || !channels.length) return true;
    for (let i = 0; i < channels[0].length; i++) {
      let sample = 0;
      for (const channel of channels) sample += channel[i];
      this.view.setFloat32(this.offset, Math.max(-1, Math.min(1, sample / channels.length)), true);
      this.offset += 4;
      if (this.offset === this.frame.byteLength) this.emit();
    }
    return true;
  }
}

registerProcessor("pcm-source", PCMSource);
