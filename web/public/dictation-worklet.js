// Dictation recorder: hands the mono samples of the microphone to the main thread, with a level (RMS) per block.
class DictationProcessor extends AudioWorkletProcessor {
  process(inputs) {
    const ch = inputs[0] && inputs[0][0];
    if (ch && ch.length) {
      let sum = 0;
      for (let i = 0; i < ch.length; i++) sum += ch[i] * ch[i];
      this.port.postMessage({ samples: ch.slice(), level: Math.sqrt(sum / ch.length) });
    }
    return true;
  }
}
registerProcessor('dictation-processor', DictationProcessor);
