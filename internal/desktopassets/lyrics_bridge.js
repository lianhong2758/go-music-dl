(() => {
  if (top !== window || location.origin !== 'http://127.0.0.1:37777' || !location.pathname.startsWith('/music/')) return;
  addEventListener('DOMContentLoaded', () => {
    const player = window.ap;
    if (!player?.audio) return;
    const audio = player.audio;
    const post = typeof sendDesktopLyrics === 'function' ? sendDesktopLyrics
      : message => window.ipc.postMessage('lyrics:' + message);
    const send = data => post('data:' + JSON.stringify(data));
    const button = document.createElement('button');
    button.className = 'rt-btn';
    button.type = 'button';
    button.innerHTML = '<i class="fa-solid fa-closed-captioning"></i>';
    button.onclick = () => post('toggle');
    button.oncontextmenu = event => { event.preventDefault(); post('lock'); };
    document.getElementById('scheduled-playback-toolbar-button')?.before(button);
    let active = false, timer, key, request, generation = 0, waiting = false;
    async function load(song, id) {
      if (!song) return;
      request = new AbortController();
      try {
        const path = song.raw_lrc || song.lrc || window.buildLyricRequestURL({...song, id:song.custom_id});
        const url = new URL(path, location.href);
        if (url.origin !== location.origin || url.pathname !== '/music/lyric') return;
        const response = await fetch(url, {signal:request.signal});
        if (!response.ok) return;
        const raw = await response.text();
        if (id !== generation || !active || raw.length > 512000) return;
        const offset = Number(raw.match(/\[offset:\s*([+-]?\d+)\]/i)?.[1] || 0);
        // Expand repeated LRC timestamps before using the shared karaoke parser.
        const normalized = raw.replace(/\r/g, "").replace(/\[(\d+):(\d{2})\]/g,'[$1:$2.000]')
          .replace(/^(\[\d+:\d+\.\d+\](?:\[\d+:\d+\.\d+\])+)([^\[\r\n]*)$/gm,
            (_, stamps, text) => stamps.match(/\[[^\]]+\]/g).map(s => s + text).join('\n'));
        const {groups} = window.KaraokeLyrics.parse(normalized);
        send({id,groups,offset});
      } catch (err) {
        if (err.name !== 'AbortError') console.warn('Desktop lyrics unavailable',err);
      }
    }
    function sync(event) {
      if (!active) return;
      const song = player.list.audios[player.list.index];
      const next = song?.url || '';
      if (next !== key) {
        key = next;
        request?.abort();
        waiting = false;
        send({id:++generation,title:song?.name || 'MusicDL',artist:song?.artist || '等待播放'});
        load(song,generation);
      }
      if (event?.type === 'waiting') waiting = true;
      if (['playing','canplay','seeked'].includes(event?.type)) waiting = false;
      send({id:generation, position:audio.currentTime*1000, speed:audio.playbackRate,
        running:!audio.paused && !audio.ended && !audio.seeking && !waiting && audio.readyState>=3,
        paused:audio.paused, hard:!!event});
    }
    for (const name of ['play','pause','playing','waiting','canplay','seeking','seeked','ratechange','ended','emptied','loadedmetadata'])
      audio.addEventListener(name,sync);
    for (const name of ['listswitch','listclear']) player.on(name,()=>queueMicrotask(sync));
    window.desktopLyrics = (show,locked) => {
      button.title = (show ? '隐藏' : '显示') + '桌面歌词 (Ctrl+Alt+L) · 右键' + (locked?'解锁':'锁定');
      button.style.color = show ? 'var(--primary, #00bcd4)' : '';
      button.setAttribute('aria-label',button.title);
      button.setAttribute('aria-pressed',show);
      if (active === show && timer) return;
      clearInterval(timer);
      active = show;
      request?.abort();
      key = null;
      if (show) { sync(); timer = setInterval(sync,1000); }
    };
    post('hello');
  });
})();
