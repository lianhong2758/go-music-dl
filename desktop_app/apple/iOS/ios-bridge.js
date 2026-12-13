// Loaded in the main frame before the shared APlayer adapter. Tag replies so
// an asynchronous response from a previous page cannot drive the new player.
(() => {
  const id = Array.from(crypto.getRandomValues(new Uint32Array(4))).join('-');
  window.MusicDLNative = {
    id,
    postMessage(text) { window.webkit.messageHandlers.musicdl.postMessage({ id, text }); },
  };
  document.addEventListener('DOMContentLoaded', () => {
    for (const key of ['embed-download', 'vg-export-video', 'vg-change-cover',
                       'vg-change-audio', 'vg-change-lyric', 'normalize-playback-volume']) {
      document.getElementById('setting-' + key)?.closest('.cookie-item')?.remove();
    }
    const style = document.createElement('style');
    style.textContent = `#desktop-lan-settings-section, #auth-float-form,
      .download-dir-control, #vg-feature-export-video { display:none !important; }
      .song-card .cover-wrapper { pointer-events:none; }`;
    document.head.appendChild(style);
    const hint = document.getElementById('setting-download-dir-hint');
    if (hint) hint.textContent = '原始音频和独立歌词保存在「文件 → 我的 iPhone / iPad → MusicDL → Downloads」。iOS 版不内嵌元数据，不支持视频生成。';
    // iOS ignores writes to HTMLMediaElement.volume. Translate APlayer's
    // virtual element volume into a gain for AVPlayer, not system volume.
    const audio = window.ap?.audio;
    if (!audio) return;
    let gain = audio.volume;
    Object.defineProperty(audio, 'volume', {
      configurable: true, get: () => gain,
      set(value) {
        if (!Number.isFinite(value) || gain === value) return;
        gain = Math.min(1, Math.max(0, value));
        audio.dispatchEvent(new Event('volumechange'));
      },
    });
  }, { once: true });
})();
