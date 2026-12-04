# Screenshots of Home Assistant Installer

Seven pictures that this program shows on its mini PC pages are screenshots of
**Home Assistant Installer**, a program by the Open Home Foundation:

- Project: <https://github.com/home-assistant/installer>
- Version shown: 1.0.0-beta.1 (its Windows build, and the system it puts on the USB stick)
- The pinned download is 1.0.0-beta.2; these pictures have not been retaken.
- Licence: Apache License 2.0. `LICENSE` in this folder is a copy of the project's own
  `LICENSE` file at that version, unchanged. The project has no `NOTICE` file at that version.

This program is not affiliated with the Open Home Foundation. The Apache License grants no
right to the foundation's names or marks (its section 6).

## The files

All under `wizard/public/shots/`, and embedded in the program from there:

| File | What it shows |
|---|---|
| `win_setup.webp` | the last window of Home Assistant Installer's own setup on Windows |
| `hai_choose.webp` | Home Assistant Installer asking what to install on |
| `hai_admin.webp` | Home Assistant Installer asking for administrator access |
| `hai_stick.webp` | Home Assistant Installer's list of drives, a USB stick selected |
| `hai_done.webp` | Home Assistant Installer saying "Almost there" after writing the stick |
| `live_disks.webp` | the installer on the mini PC's screen, listing the disks |
| `live_done.webp` | the installer on the mini PC's screen saying that Home Assistant OS is installed |

The screenshots were taken in a test on virtual machines (Windows 11, and a virtual mini PC).

## What was changed

The pictures are unmodified apart from cropping, scaling and an orange frame:

- **cropping:** each picture is cut to the program's window, without the rest of the screen;
- **scaling:** the four pictures of the program's main window were scaled down to 1000 pixels
  wide, and every picture was saved as WebP;
- **orange frame:** `win_setup.webp`, `hai_choose.webp`, `hai_admin.webp` and `hai_stick.webp`
  have an orange frame added around the button or choice to click. `hai_done.webp`,
  `live_disks.webp` and `live_done.webp` have none.

One more picture on those pages shows a window of Windows itself (Microsoft Defender
SmartScreen), not Home Assistant Installer, and is not covered here.
