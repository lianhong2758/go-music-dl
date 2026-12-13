// From desktop/: npm install --prefix target/web-test --ignore-scripts jsdom@26
// PowerShell: $env:NODE_PATH=(Resolve-Path target/web-test/node_modules).Path; node --test tests/lyrics.cjs
const { JSDOM } = require('jsdom');
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const read = path => fs.readFileSync(path,'utf8');

test('synchronize the existing player parser with the desktop overlay', async t => {
  const page = new JSDOM('<button id="scheduled-playback-toolbar-button"></button>', {
    url:'http://127.0.0.1:37777/music/', runScripts:'outside-only'
  }).window;
  const html = read('../internal/desktopassets/lyrics.html');
  const ui = new JSDOM(html,{runScripts:'outside-only',pretendToBeVisual:true}).window;
  t.after(()=>{page.close();ui.close()});
  const actions=[];
  ui.ipc = {postMessage:s=>actions.push(s)};
  let now=0;
  ui.performance.now = () => now;
  ui.eval(html.match(/<script>([\s\S]*?)<\/script>/)[1]);
  assert.equal(actions.shift(),'ready');
  ui.configure(true,false,null);
  const app = read('../internal/web/templates/static/js/app.js');
  page.eval(app.slice(app.indexOf('const KaraokeLyrics ='),app.indexOf('window.KaraokeLyrics = KaraokeLyrics;'))+'window.KaraokeLyrics = KaraokeLyrics;');
  const audio = Object.assign(new page.EventTarget(),{readyState:4,currentTime:1.25,paused:false,playbackRate:2});
  const song = {url:'a',name:'track',artist:'artist',lrc:'/music/lyric?id=1'};
  page.ap = {audio,list:{index:0,audios:[song]},on(){}};
  page.fetch = async()=>({ok:true,text:async()=> '[00:01.00]前[00:01.50]后\n[00:02.00]下一句\n[00:02.00]translation'});
  page.ipc = {postMessage(s) {
    if(s.startsWith('lyrics:data:')) ui.receive(JSON.parse(s.slice(12)));
  }};
  page.eval(read('../internal/desktopassets/lyrics_bridge.js'));
  await new Promise(resolve=>page.addEventListener('DOMContentLoaded',resolve));
  page.desktopLyrics(true,false);
  await new Promise(resolve=>setImmediate(resolve));
  const first = ui.document.querySelector('#first');
  assert.equal(first.textContent,'前后');
  assert.equal(first.firstChild.style.getPropertyValue('--p'),'50%');
  now=400;
  ui.eval('draw()');
  assert.equal(first.textContent,'下一句');
  ui.document.querySelector('#mode').click();
  assert.equal(ui.document.querySelector('#second').textContent,'translation');
  audio.currentTime=1.1;
  audio.paused=true;
  audio.dispatchEvent(new page.Event('pause'));
  now=6000;
  ui.eval('draw()');
  assert.equal(first.textContent,'前后');
  ui.receive({id:0,groups:[],offset:0});
  assert.equal(first.textContent,'前后');
  page.desktopLyrics(false,false);
});

test('vertical lyrics keep upright graphemes, timing, line mode and mask direction', t => {
  const html = read('../internal/desktopassets/lyrics.html');
  const ui = new JSDOM(html,{runScripts:'outside-only',pretendToBeVisual:true}).window;
  t.after(()=>ui.close());
  const actions=[], glyphs=[];
  ui.ipc = {postMessage:s=>actions.push(s)};
  ui.CanvasRenderingContext2D = class {};
  const ctx = {
    save(){},restore(){},scale(){},strokeText(){},
    translate(x){this.column=x},
    clearRect(){glyphs.length=0},
    measureText(text){return {width:text.length*20}},
    createLinearGradient(...coords){
      return {coords,addColorStop(p){this.progress=p}};
    },
    fillText(text,x,y){glyphs.push({text,x:this.column+x,y,...this.fillStyle})},
    getImageData(){return {data:[0,0,0,255]}}
  };
  ui.HTMLCanvasElement.prototype.getContext=()=>ctx;
  ui.eval(html.match(/<script>([\s\S]*?)<\/script>/)[1]);
  ui.configure(true,false,{mode:1});
  ui.receive({id:1,title:'song',artist:'artist'});
  ui.receive({id:1,groups:[{start:0,lines:[
    {words:[{text:'春风',start:0,end:1000},{text:'👩‍🎤',start:1000,end:1500}]},
    {text:'译文'}
  ]}],offset:0});
  ui.receive({id:1,position:750,paused:true,running:false,speed:1});
  const direction=ui.document.querySelector('#direction');
  assert.equal(direction.textContent,'竖排');
  actions.length=0;
  direction.click();
  assert.equal(actions.length,1); // No portrait mask sent for the old landscape window.
  const saved=JSON.parse(actions[0].slice('style:'.length));
  assert.equal(saved.vertical,true);
  assert.equal(saved.mode,1);
  ui.innerWidth=240; ui.innerHeight=760; ui.onresize();
  assert.ok(actions.at(-1).startsWith('mask:'));
  assert.deepEqual(glyphs.map(g=>g.text),['春','风','👩‍🎤','译','文']);
  assert.deepEqual(glyphs.map(g=>g.progress),[1,.5,0,0,0]);
  assert.ok(glyphs[0].x>glyphs[3].x && glyphs[0].y<glyphs[1].y);
  assert.ok(glyphs.every(g=>g.coords[3]>g.coords[1]));
  ui.document.querySelector('#mode').click();
  assert.equal(glyphs.length,3);
  direction.click();
  ui.innerWidth=920; ui.innerHeight=182; ui.onresize();
  assert.equal(glyphs[0].text,'春风');
  ui.innerWidth=240; ui.innerHeight=760;
  ui.configure(true,true,saved);
  assert.equal(direction.textContent,'横排');
  assert.equal(glyphs.length,5);
});
