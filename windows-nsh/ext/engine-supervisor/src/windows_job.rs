use std::{
    io,
    os::windows::{
        ffi::OsStrExt,
        io::{AsRawHandle, FromRawHandle, OwnedHandle},
    },
    path::Path,
    ptr::{null, null_mut},
    sync::Mutex,
};
use windows_sys::Win32::System::{
    JobObjects::{
        CreateJobObjectW, JOBOBJECT_EXTENDED_LIMIT_INFORMATION, JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
        JobObjectExtendedLimitInformation, SetInformationJobObject,
    },
    Threading::{
        CREATE_NO_WINDOW, CreateProcessW, DeleteProcThreadAttributeList,
        EXTENDED_STARTUPINFO_PRESENT, InitializeProcThreadAttributeList, PROCESS_INFORMATION,
        PROC_THREAD_ATTRIBUTE_JOB_LIST, STARTUPINFOEXW, UpdateProcThreadAttribute,
    },
};

pub(super) static ENGINE_JOB: Mutex<Option<OwnedHandle>> = Mutex::new(None);

pub(super) fn spawn(exe: &Path) -> io::Result<OwnedHandle> {
    let exe = std::path::absolute(exe)?;
    let path: Vec<u16> = exe.as_os_str().encode_wide().chain([0]).collect();
    let directory: Vec<u16> = exe.parent().unwrap().as_os_str().encode_wide().chain([0]).collect();
    let mut command_line: Vec<u16> = [b'"' as u16]
        .into_iter()
        .chain(path[..path.len() - 1].iter().copied())
        .chain([b'"' as u16, 0])
        .collect();

    // 把 Job 随进程一起创建，避免界面恰好在启动与加入 Job 之间被终止。
    unsafe {
        let handle = CreateJobObjectW(null(), null());
        if handle.is_null() {
            return Err(io::Error::last_os_error());
        }
        let job = OwnedHandle::from_raw_handle(handle);
        let mut limits = JOBOBJECT_EXTENDED_LIMIT_INFORMATION::default();
        limits.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
        if SetInformationJobObject(
            job.as_raw_handle(),
            JobObjectExtendedLimitInformation,
            (&raw const limits).cast(),
            size_of::<JOBOBJECT_EXTENDED_LIMIT_INFORMATION>() as u32,
        ) == 0
        {
            return Err(io::Error::last_os_error());
        }

        let mut size = 0;
        InitializeProcThreadAttributeList(null_mut(), 1, 0, &mut size);
        let mut storage = vec![0usize; size.div_ceil(size_of::<usize>())];
        let attributes = storage.as_mut_ptr().cast();
        if InitializeProcThreadAttributeList(attributes, 1, 0, &mut size) == 0 {
            return Err(io::Error::last_os_error());
        }

        let mut startup = STARTUPINFOEXW::default();
        startup.StartupInfo.cb = size_of::<STARTUPINFOEXW>() as u32;
        startup.lpAttributeList = attributes;
        let mut process = PROCESS_INFORMATION::default();
        let result = if UpdateProcThreadAttribute(
            attributes,
            0,
            PROC_THREAD_ATTRIBUTE_JOB_LIST as usize,
            (&raw const handle).cast(),
            size_of_val(&handle),
            null_mut(),
            null(),
        ) != 0
            && CreateProcessW(
                path.as_ptr(),
                command_line.as_mut_ptr(),
                null(),
                null(),
                0,
                CREATE_NO_WINDOW | EXTENDED_STARTUPINFO_PRESENT,
                null(),
                directory.as_ptr(),
                &startup.StartupInfo,
                &mut process,
            ) != 0
        {
            drop(OwnedHandle::from_raw_handle(process.hThread));
            drop(OwnedHandle::from_raw_handle(process.hProcess));
            Ok(job)
        } else {
            Err(io::Error::last_os_error())
        };
        DeleteProcThreadAttributeList(attributes);
        result
    }
}
