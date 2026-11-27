# go-webview2: what is vendored and what was changed

Upstream: `github.com/wailsapp/go-webview2` **v1.0.23** (2025-11-13), MIT licence (`LICENSE`,
copyright the Wails authors). Wired in with `replace github.com/wailsapp/go-webview2 =>
./third_party/go-webview2` in the repository's `go.mod`. Only `pkg/edge`, `pkg/combridge`,
`internal/w32` and `webviewloader` are used (`internal/window/window_windows.go`).

## Removed (not needed to build `pkg/edge`)

- `pkg/webview2`: **it must never be imported.** Its `init` panics at program start on amd64
  (`compileCallback: argument size is larger than uintptr`), and a windowsgui program then
  dies before `main` without a message. A test (`internal/window/imports_test.go`) fails if any
  file in the repository imports it, or if the folder comes back.
- The embedded `WebView2Loader.dll` files and `webviewloader/native_module*.go`,
  `pkg/edge/create_env_native.go`: they belong to the `native_webview2loader` build tag, which is
  not used (the default build loads the runtime's own client DLL through a pure Go loader).
- Upstream tests (they need `testify`), the README, CHANGELOG, Taskfile, `go.sum`.
- `go.mod` is cut to `golang.org/x/sys` (the dropped files were the only users of `go-winloader`
  and `testify`).

## Edits to upstream code (each marked `PATCH` in the source)

1. `pkg/edge/chromium.go`, `Embed`: when the environment never comes up, upstream goes on to
   call `Init` on a web view that does not exist and panics. Now `Embed` returns `false`.
2. `pkg/edge/chromium.go`, `CreateCoreWebView2ControllerCompleted`: when creating the controller
   failed, upstream dereferences the nil controller inside a COM callback and the process dies
   without a word. Now the error callback is called and the function returns.
3. `pkg/edge/chromium.go`, `errorCallback`: upstream calls `os.Exit(1)` after the caller's error
   callback, so no caller can ever fall back; this is what killed the prototype silently in a
   session without a desktop. Removed: the callback decides.
4. Crash reports (not a bug fix, a missing option): `Chromium.CustomCrashReporting`,
   `webviewloader.WithCustomCrashReporting`, an `ICoreWebView2EnvironmentOptions3` vtable
   (IID `4A5C436E-A9E3-4A2E-89C3-910D3513F5CC`, `get_IsCustomCrashReportingEnabled` then
   `put_`) registered next to Options and Options2, and `combridge.New3`. With
   `CustomCrashReporting = true` the runtime is told not to send crash dumps to Microsoft.

5. `pkg/edge/chromium.go`, `Embed`'s message loop: `GetMessageW` returns -1 on an error, and
   upstream stopped only on 0, so an error spun the loop forever. Now it stops on `<= 0`
   (audit MED-03). Not run on Windows.
6. `webviewloader/env_create.go`: `runtime.KeepAlive(userDataPtr)` after the call that gets the
   pointer as a bare number (audit MED-03). Not run on Windows.

Edits 1 and 2 were made and proven in the Windows prototype; 3 and 4 were made for the
integration and compile on Windows, but have not run on Windows yet; 5 and 6 likewise.
