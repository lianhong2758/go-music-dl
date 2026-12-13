// Installed at document start for the local Go origin only. Keep APlayer as the view,
// but never give its HTMLMediaElement a real stream or a second Android media session.
(() => {
  const port = window.MusicDLNative;
  if (window.top !== window || !port) return;
  Object.defineProperty(navigator, 'mediaSession', { configurable: true, value: null });

  Object.defineProperty(window, 'ap', {
    configurable: true,
    set(player) {
      Object.defineProperty(window, 'ap', { configurable: true, writable: true, value: player });
      if (player?.audio && player.list) attach(player);
    },
  });

  function attach(ap) {
    const { audio, list } = ap;
    const post = data => port.postMessage(JSON.stringify(data));
    const emit = event => audio.dispatchEvent(new Event(event));
    let ready = false, applying = false, scheduled = false, seq = 0;
    let pending = {}, dirty = false, urls = [];
    let src = '', duration = 0, position = 0, buffered = 0, paused = true;
    let metadata = false, wasPlaying = false, wasPaused = true, lastError = '';
    let lyrics = !!window.musicDlBluetoothLyricEnabled;
    const mode = () => ap.options.loop === 'one' ? 2 : ap.options.order === 'random' ? 1 : 0;
    const volume = () => audio.muted ? 0 : audio.volume;

    // APlayer emits list events before it mutates the array. Coalesce the full operation.
    function change(delta, listChanged = false) {
      if (applying) return;
      Object.assign(pending, delta);
      dirty ||= listChanged;
      if (ready && !scheduled) {
        scheduled = true;
        queueMicrotask(flush);
      }
    }
    function flush() {
      scheduled = false;
      if (dirty) {
        urls = list.audios.map(t => t.url);
        pending.queue = list.audios;
        pending.index = list.index;
        dirty = false;
      }
      if (!Object.keys(pending).length) return;
      post({ ...pending, seq: ++seq });
      pending = {};
    }

    for (const event of ['listadd', 'listremove', 'listclear']) ap.on(event, () => change({}, true));
    ap.on('listswitch', ({ index }) => change({ index }, urls[index] !== list.audios[index]?.url));
    audio.addEventListener('volumechange', () => change({ volume: volume() }));
    audio.addEventListener('ratechange', () => change({ speed: audio.playbackRate }));
    for (const name of ['order', 'loop']) {
      let value = ap.options[name];
      Object.defineProperty(ap.options, name, {
        configurable: true, get: () => value, set(next) { value = next; change({ mode: mode() }); },
      });
    }
    Object.defineProperty(window, 'musicDlBluetoothLyricEnabled', {
      configurable: true, get: () => lyrics, set(value) { lyrics = !!value; change({ lyrics }); },
    });
    const label = document.querySelector('label[for="setting-bluetooth-lyric"]');
    if (label?.querySelector('.setting-toggle-text') && label.nextElementSibling) {
      label.querySelector('.setting-toggle-text').textContent = '锁屏 / 蓝牙歌词';
      label.nextElementSibling.textContent = '开启后，当前歌词将显示在系统媒体标题中，通知栏、锁屏和部分蓝牙设备均可看到。';
    }

    function seek(seconds) {
      if (applying || !Number.isFinite(seconds)) return;
      position = Math.max(0, seconds);
      change({ position: Math.round(position * 1000) });
      emit('seeked');
    }
    Object.defineProperties(audio, {
      src: { get: () => src, set(value) {
        src = value;
        position = buffered = 0;
        duration = Number(list.audios[list.index]?.duration) || 0;
        metadata = false;
      } },
      currentSrc: { get: () => src },
      currentTime: { get: () => position, set: seek },
      duration: { get: () => duration },
      readyState: { get: () => wasPlaying ? 4 : duration > 0 ? 1 : 0 },
      paused: { get: () => paused },
      buffered: { get: () => ({ length: buffered > 0 ? 1 : 0, start: () => 0, end: () => buffered }) },
      fastSeek: { value: seek },
      play: { value() {
        if (!applying && list.audios.length) {
          paused = false;
          change({ play: true, speed: audio.playbackRate, volume: volume(), mode: mode(), lyrics });
        }
        return Promise.resolve();
      } },
      pause: { value() {
        if (!applying) { paused = true; change({ play: false }); }
      } },
    });

    function render(state) {
      const initial = Array.isArray(state.queue);
      if (initial) {
        pending = {};
        dirty = false;
        urls = state.queue.map(t => t.url);
        list.clear();
        list.add(state.queue);
      }
      if (!list.audios.length) {
        wasPlaying = false;
        wasPaused = paused = true;
        return;
      }
      const switched = initial || state.index !== list.index;
      if (switched) list.switch(state.index);
      const previous = position;
      position = state.position / 1000;
      buffered = state.buffered / 1000;
      const length = state.duration / 1000 || Number(list.audios[state.index]?.duration) || 0;
      const newDuration = duration !== length;
      duration = length;
      paused = !state.play;
      if (paused !== wasPaused || paused !== ap.paused || (switched && !paused)) emit(paused ? 'pause' : 'play');
      if (state.playing && (!wasPlaying || switched)) emit('playing');
      if (!state.playing && wasPlaying && !paused) emit('waiting');
      wasPlaying = state.playing;
      wasPaused = paused;
      if (duration && (!metadata || newDuration)) emit('durationchange');
      if (duration && !metadata) {
        metadata = true;
        // A deferred IndexedDB seek is a real user position, not native feedback.
        queueMicrotask(() => emit('loadedmetadata'));
      }
      if (Math.abs(previous - position) > 1.8) emit('seeked');
      emit('timeupdate');
      emit('progress');
      if (state.error && lastError !== state.error) ap.notice('播放失败：' + state.error);
      lastError = state.error;
    }

    port.onmessage = ({ data }) => {
      const state = JSON.parse(data);
      if (state.rejected) {
        paused = true;
        ap.setUIPaused();
        ap.notice('无法启动原生播放，请检查播放地址或重新加载页面');
        return;
      }
      if (state.seq < seq || scheduled) return;
      if (Array.isArray(state.queue)) {
        ready = true;
        // IndexedDB can finish before the service binds. Its automatic pause must not
        // overwrite a live session when returning from the notification or refreshing.
        if (!state.queue.length || pending.play === true) {
          change({ lyrics, speed: audio.playbackRate, volume: volume(), mode: mode() }, !!list.audios.length);
          return;
        }
      }
      applying = true;
      try { render(state); } finally { applying = false; }
    };
    post({ ready: true });
  }
})();
