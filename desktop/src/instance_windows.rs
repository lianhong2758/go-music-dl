//! A named auto-reset event is both the session-wide instance guard and a
//! pending "show" request. A second launch can signal before the UI is ready.
use crate::{tray_windows::TrayAction, DesktopEvent};
use std::os::windows::io::{AsRawHandle, FromRawHandle, OwnedHandle};
use tao::event_loop::EventLoopProxy;
use windows::{
    core::{w, PCWSTR},
    Win32::{
        Foundation::{GetLastError, ERROR_ALREADY_EXISTS, HANDLE, WAIT_OBJECT_0},
        System::Threading::{CreateEventW, SetEvent, WaitForSingleObject, INFINITE},
    },
};

pub struct Instance(OwnedHandle);

pub fn claim(minimized: bool) -> windows::core::Result<Option<Instance>> {
    claim_named(w!("Local\\MusicDL.Rust.Desktop.Show.v1"), minimized)
}

fn claim_named(name: PCWSTR, minimized: bool) -> windows::core::Result<Option<Instance>> {
    unsafe {
        let event = CreateEventW(None, false, false, name)?;
        let exists = GetLastError() == ERROR_ALREADY_EXISTS;
        // CreateEventW returns a new handle even when the event already exists.
        let owner = OwnedHandle::from_raw_handle(event.0);
        if exists {
            if !minimized {
                SetEvent(event)?;
            }
            return Ok(None);
        }
        Ok(Some(Instance(owner)))
    }
}

impl Instance {
    fn wait(&self, timeout: u32) -> bool {
        unsafe { WaitForSingleObject(HANDLE(self.0.as_raw_handle()), timeout) == WAIT_OBJECT_0 }
    }

    pub fn listen(self, proxy: EventLoopProxy<DesktopEvent>) {
        // Block without polling. Windows releases the handle on process exit.
        std::thread::spawn(move || {
            while self.wait(INFINITE) {
                if proxy
                    .send_event(DesktopEvent::Tray(TrayAction::Show))
                    .is_err()
                {
                    break;
                }
            }
        });
    }
}

#[test]
fn duplicate_launch_signals_existing_instance_only_for_interactive_launch() {
    let name = windows::core::HSTRING::from(format!("Local\\MusicDL.Test.{}", std::process::id()));
    let claim = |minimized| claim_named(PCWSTR(name.as_ptr()), minimized).unwrap();
    let first = claim(false).unwrap();
    assert!(claim(true).is_none());
    assert!(!first.wait(0));
    assert!(claim(false).is_none());
    assert!(first.wait(0));
    assert!(!first.wait(0));
    drop(first);
    assert!(claim(false).is_some());
}
