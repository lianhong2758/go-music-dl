use crate::{taskbar_windows::TaskbarAction, DesktopEvent};
use serde_json::{json, Value};
use std::{fs, path::PathBuf};
use tao::{
    event_loop::{EventLoop, EventLoopProxy, EventLoopWindowTarget},
    platform::windows::{MonitorHandleExtWindows, WindowBuilderExtWindows, WindowExtWindows},
    window::{Window, WindowBuilder},
};
use windows::Win32::{Foundation::HWND, UI::WindowsAndMessaging::*};
use wry::{WebContext, WebView, WebViewBuilder};

pub struct Lyrics {
    proxy: EventLoopProxy<DesktopEvent>,
    overlay: Option<(WebView, Window)>,
    path: PathBuf,
    settings: Value,
    loaded: bool,
    visible: bool,
    locked: bool,
}

impl Lyrics {
    pub fn new(events: &EventLoop<DesktopEvent>, path: PathBuf) -> Self {
        let settings = fs::read(&path)
            .ok()
            .and_then(|v| serde_json::from_slice::<Value>(&v).ok())
            .filter(Value::is_object)
            .unwrap_or(json!({}));
        Self {
            proxy: events.create_proxy(),
            overlay: None,
            path,
            settings,
            loaded: false,
            visible: false,
            locked: false,
        }
    }

    fn position_keys(&self) -> (&'static str, &'static str) {
        if self.settings["style"]["vertical"] == true {
            ("vx", "vy")
        } else {
            ("x", "y")
        }
    }

    fn remember_position(&mut self) {
        let (x, y) = self.position_keys();
        if let Some((_, w)) = &self.overlay {
            if let Ok(p) = w.outer_position() {
                self.settings[x] = json!(p.x);
                self.settings[y] = json!(p.y);
            }
        }
    }

    fn place(&self, window: &Window, target: &EventLoopWindowTarget<DesktopEvent>) {
        use windows::Win32::Graphics::Gdi::{GetMonitorInfoW, HMONITOR, MONITORINFO};
        let (x, y) = self.position_keys();
        let saved = self.settings[x]
            .as_i64()
            .zip(self.settings[y].as_i64())
            .and_then(|(x, y)| Some((i32::try_from(x).ok()?, i32::try_from(y).ok()?)));
        let previous = target.available_monitors().find(|m| {
            let p = m.position();
            let s = m.size();
            saved.is_some_and(|(x, y)| {
                (p.x..p.x + s.width as i32).contains(&x)
                    && (p.y..p.y + s.height as i32).contains(&y)
            })
        });
        let saved = previous.as_ref().and(saved);
        let Some(m) = previous
            .or_else(|| window.current_monitor())
            .or_else(|| target.primary_monitor())
        else {
            return;
        };
        let mut info = MONITORINFO {
            cbSize: std::mem::size_of::<MONITORINFO>() as u32,
            ..Default::default()
        };
        if !unsafe { GetMonitorInfoW(HMONITOR(m.hmonitor() as _), &mut info) }.as_bool() {
            return;
        }
        let work = info.rcWork;
        let px = |dip: f64| (dip * m.scale_factor()).round() as i32;
        let (width, height) = (work.right - work.left, work.bottom - work.top);
        let vertical = self.settings["style"]["vertical"] == true;
        let (w, h) = if vertical {
            (px(240.), px(760.))
        } else {
            (px(920.), px(182.))
        };
        let (w, h) = (w.min(width), h.min(height));
        let (x, y) = saved.unwrap_or_else(|| {
            if vertical {
                (work.right - w - px(20.), work.top + (height - h) / 2)
            } else {
                (work.left + (width - w) / 2, work.bottom - h - px(40.))
            }
        });
        // Apply the complete bounds in one call so the borderless WebView receives WM_SIZE.
        unsafe {
            let _ = SetWindowPos(
                HWND(window.hwnd() as _),
                None,
                x.clamp(work.left, work.right - w),
                y.clamp(work.top, work.bottom - h),
                w,
                h,
                SWP_NOACTIVATE | SWP_NOZORDER,
            );
        }
    }

    fn create(
        &self,
        target: &EventLoopWindowTarget<DesktopEvent>,
        ctx: &mut WebContext,
    ) -> Result<(WebView, Window), Box<dyn std::error::Error>> {
        let window = WindowBuilder::new()
            .with_title("MusicDL 桌面歌词")
            .with_visible(false)
            .with_focused(false)
            .with_resizable(false)
            .with_decorations(false)
            .with_always_on_top(true)
            .with_skip_taskbar(true)
            .with_transparent(false)
            .build(target)?;
        self.place(&window, target);
        let proxy = self.proxy.clone();
        let view = WebViewBuilder::new(&window)
            .with_web_context(ctx)
            .with_transparent(false)
            .with_background_color((16, 24, 32, 255))
            .with_html(include_str!("../../internal/desktopassets/lyrics.html"))
            .with_navigation_handler(|url| {
                url == "about:blank" || url.starts_with("data:text/html")
            })
            .with_new_window_req_handler(|_| false)
            .with_ipc_handler(move |req| {
                let msg = req.body();
                let event = match msg.as_str() {
                    "prev" => DesktopEvent::Taskbar(TaskbarAction::Previous),
                    "next" => DesktopEvent::Taskbar(TaskbarAction::Next),
                    "play" => DesktopEvent::Taskbar(TaskbarAction::Toggle),
                    _ => DesktopEvent::Lyrics(msg.clone()),
                };
                let _ = proxy.send_event(event);
            })
            .build()?;
        Ok((view, window))
    }

    pub fn handle(
        &mut self,
        msg: &str,
        target: &EventLoopWindowTarget<DesktopEvent>,
        main: &WebView,
        ctx: &mut WebContext,
    ) {
        if let Some(mask) = msg.strip_prefix("mask:") {
            if let Some((_, w)) = &self.overlay {
                if self.visible && install_mask(HWND(w.hwnd() as _), mask) {
                    unsafe {
                        let _ = ShowWindow(HWND(w.hwnd() as _), SW_SHOWNOACTIVATE);
                    }
                }
            }
            return;
        }
        if let Some(payload) = msg.strip_prefix("data:") {
            if let Some((view, _)) = &self.overlay {
                if self.visible {
                    // Serialize as a string, never concatenate untrusted lyrics as executable code.
                    let _ = view.evaluate_script(&format!(
                        "window.receive?.(JSON.parse({}))",
                        json!(payload)
                    ));
                }
            }
            return;
        }
        match msg {
            "hello" => {
                self.visible = self.settings["show"] == true;
            }
            "toggle" => {
                self.visible = !self.visible;
                self.locked = false;
            }
            "hide" => {
                self.visible = false;
                self.locked = false;
            }
            "lock" => {
                if !self.visible {
                    return;
                }
                self.locked = !self.locked;
            }
            "ready" => self.loaded = true,
            "cursor" => {
                // Clipped pixels pass mouse input through to the desktop, including
                // the gap between the lyrics and controls. Use screen coordinates.
                if self.visible && !self.locked {
                    if let Some((view, w)) = &self.overlay {
                        let mut point = windows::Win32::Foundation::POINT::default();
                        let mut rect = windows::Win32::Foundation::RECT::default();
                        unsafe {
                            if GetCursorPos(&mut point).is_ok()
                                && GetWindowRect(HWND(w.hwnd() as _), &mut rect).is_ok()
                            {
                                let inside = (rect.left..rect.right).contains(&point.x)
                                    && (rect.top..rect.bottom).contains(&point.y);
                                let _ = view
                                    .evaluate_script(&format!("window.hoverLyrics?.({inside})"));
                            }
                        }
                    }
                }
                return;
            }
            "drag" if !self.locked => {
                if let Some((_, w)) = &self.overlay {
                    let _ = w.drag_window();
                }
                return;
            }
            "save" => {}
            _ => {
                if let Some(value) = msg
                    .strip_prefix("style:")
                    .filter(|v| v.len() < 512)
                    .and_then(|v| serde_json::from_str::<Value>(v).ok())
                    .filter(Value::is_object)
                {
                    let resize =
                        (value["vertical"] == true) != (self.settings["style"]["vertical"] == true);
                    if resize {
                        self.remember_position();
                    }
                    self.settings["style"] = value;
                    if resize {
                        if let Some((_, w)) = &self.overlay {
                            // Show only after receiving the mask for the new layout.
                            unsafe {
                                let _ = ShowWindow(HWND(w.hwnd() as _), SW_HIDE);
                            }
                            self.place(w, target);
                        }
                    }
                } else {
                    return;
                }
            }
        }
        if self.visible && self.overlay.is_none() {
            match self.create(target, ctx) {
                Ok(pair) => self.overlay = Some(pair),
                Err(err) => {
                    eprintln!("Desktop lyrics: {err}");
                    self.visible = false;
                }
            }
        }
        self.settings["show"] = json!(self.visible);
        if let Some((view, w)) = &self.overlay {
            if (!self.visible || self.loaded) && msg != "save" && !msg.starts_with("style:") {
                // Only the locked overlay needs input pass-through. Visibility is
                // deferred until the WebView has produced its first glyph mask.
                unsafe {
                    let hwnd = HWND(w.hwnd() as _);
                    let mut style = GetWindowLongW(hwnd, GWL_EXSTYLE) as u32;
                    style |= WS_EX_NOACTIVATE.0 | WS_EX_TOOLWINDOW.0;
                    let flags = WS_EX_TRANSPARENT.0 | WS_EX_LAYERED.0;
                    if self.locked {
                        style |= flags;
                    } else {
                        style &= !flags;
                    }
                    SetWindowLongW(hwnd, GWL_EXSTYLE, style as i32);
                    if self.locked {
                        let _ = SetLayeredWindowAttributes(
                            hwnd,
                            windows::Win32::Foundation::COLORREF(0),
                            255,
                            LWA_ALPHA,
                        );
                    }
                    if !self.visible {
                        let _ = ShowWindow(hwnd, SW_HIDE);
                    }
                }
                let _ = view.evaluate_script(&format!(
                    "window.configure?.({},{},{})",
                    self.visible, self.locked, self.settings["style"]
                ));
            }
        }
        self.remember_position();
        if (!self.visible || self.loaded) && msg != "save" && !msg.starts_with("style:") {
            let _ = main.evaluate_script(&format!(
                "window.desktopLyrics?.({},{})",
                self.visible, self.locked
            ));
        }
        let _ = fs::write(&self.path, self.settings.to_string());
    }
}

// Apply sorted, non-overlapping scanline runs. Unlike a color key, the region
// clips the WebView2 child surface even when it is composed directly by DWM.
fn install_mask(hwnd: HWND, mask: &str) -> bool {
    use windows::Win32::{
        Foundation::{POINT, RECT},
        Graphics::Gdi::*,
    };
    if mask.len() > 2_000_000 {
        return false;
    }
    let Ok(runs) = serde_json::from_str::<Vec<[i32; 3]>>(mask) else {
        return false;
    };
    if runs.is_empty() || runs.len() > 100_000 {
        return false;
    }
    unsafe {
        let mut origin = POINT::default();
        let mut bounds = RECT::default();
        if !ClientToScreen(hwnd, &mut origin).as_bool() || GetWindowRect(hwnd, &mut bounds).is_err()
        {
            return false;
        }
        let dx = origin.x - bounds.left;
        let dy = origin.y - bounds.top;
        // RGNDATAHEADER (8 DWORDs), followed by an aligned RECT array.
        let count = runs.len() as i32;
        let mut data = vec![
            32,
            RDH_RECTANGLES as i32,
            count,
            count * 16,
            0,
            0,
            bounds.right - bounds.left,
            bounds.bottom - bounds.top,
        ];
        let mut previous = (-1, 0);
        for [y, left, right] in runs {
            if y < 0
                || y > 8192
                || left < 0
                || right <= left
                || right > 32768
                || (y, left) < previous
            {
                return false;
            }
            previous = (y, right);
            data.extend_from_slice(&[left + dx, y + dy, right + dx, y + dy + 1]);
        }
        let region = ExtCreateRegion(None, (data.len() * 4) as u32, data.as_ptr().cast());
        if region.is_invalid() {
            return false;
        }
        // Windows owns the region only after a successful call.
        if SetWindowRgn(hwnd, region, true) == 0 {
            let _ = DeleteObject(region);
            return false;
        }
        true
    }
}

#[cfg(test)]
#[test]
fn clipped_window_excludes_background_and_letter_holes() {
    use windows::{core::w, Win32::Graphics::Gdi::*};
    unsafe {
        let hwnd = CreateWindowExW(
            WS_EX_TOOLWINDOW,
            w!("STATIC"),
            w!("mask-test"),
            WS_POPUP,
            0,
            0,
            200,
            100,
            None,
            None,
            None,
            None,
        )
        .unwrap();
        assert!(install_mask(hwnd, "[[30,40,45],[30,55,60],[31,40,60]]"));
        let rgn = CreateRectRgn(0, 0, 0, 0);
        GetWindowRgn(hwnd, rgn);
        assert!(PtInRegion(rgn, 42, 30).as_bool());
        assert!(!PtInRegion(rgn, 50, 30).as_bool());
        assert!(!PtInRegion(rgn, 1, 1).as_bool());
        assert!(PtInRegion(rgn, 50, 31).as_bool());
        let _ = DeleteObject(rgn);
        DestroyWindow(hwnd).unwrap();
    }
}

// Run explicitly on a Windows desktop with the WebView2 runtime installed.
#[test]
#[ignore = "creates a native lyrics window"]
fn webview_direction_round_trip() {
    use std::time::{Duration, Instant};
    use tao::{
        event::Event,
        event_loop::{ControlFlow, EventLoopBuilder},
        platform::{run_return::EventLoopExtRunReturn, windows::EventLoopBuilderExtWindows},
    };
    use windows::Win32::Graphics::Gdi::{
        CreateRectRgn, DeleteObject, GetWindowRgn, PtInRegion, COMPLEXREGION,
    };

    let mut events = EventLoopBuilder::<DesktopEvent>::with_user_event()
        .with_any_thread(true)
        .build();
    let root = PathBuf::from("target/lyrics-webview-test");
    fs::create_dir_all(&root).unwrap();
    let mut ctx = WebContext::new(Some(root.join("webview")));
    let host = WindowBuilder::new()
        .with_visible(false)
        .build(&events)
        .unwrap();
    let main = WebViewBuilder::new(&host)
        .with_web_context(&mut ctx)
        .with_html("<html></html>")
        .build()
        .unwrap();
    let mut lyrics = Lyrics::new(&events, root.join("lyrics.json"));
    lyrics.settings = json!({});
    lyrics.handle("toggle", &events, &main, &mut ctx);
    let deadline = Instant::now() + Duration::from_secs(12);
    let mut stages = 0;
    events.run_return(|event, target, flow| {
        *flow = ControlFlow::WaitUntil(deadline);
        if Instant::now() >= deadline {
            *flow = ControlFlow::Exit;
            return;
        }
        if let Event::UserEvent(DesktopEvent::Lyrics(msg)) = event {
            lyrics.handle(&msg, target, &main, &mut ctx);
            if !msg.starts_with("mask:") {
                return;
            }
            let (view, w) = lyrics.overlay.as_ref().unwrap();
            let vertical = w.inner_size().height > w.inner_size().width;
            if vertical != (stages == 1) {
                return;
            }
            assert_eq!(lyrics.settings["style"]["vertical"] == true, vertical);
            let hwnd = HWND(w.hwnd() as _);
            unsafe {
                assert!(IsWindowVisible(hwnd).as_bool());
                let rgn = CreateRectRgn(0, 0, 0, 0);
                assert_eq!(GetWindowRgn(hwnd, rgn), COMPLEXREGION);
                assert!(!PtInRegion(rgn, 1, 1).as_bool());
                let _ = DeleteObject(rgn);
            }
            stages += 1;
            if stages == 3 {
                *flow = ControlFlow::Exit;
            } else {
                view.evaluate_script("document.getElementById('direction').click()")
                    .unwrap();
            }
        }
    });
    assert_eq!(stages, 3, "expected horizontal, vertical, horizontal masks");
    assert_eq!(lyrics.settings["style"]["vertical"], false);
    assert!(lyrics.settings["x"].is_number() && lyrics.settings["vx"].is_number());
}
