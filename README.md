# easyfunlearning

Daily exercises for a kid, spread over check-in times. The parent writes and publishes them with Claude Code, the kid answers on a website, and a popup on the kid's computer announces each check-in.

Spec: [docs/SPEC.md](docs/SPEC.md)

## Install the server

A Dokku app at `https://easyfunlearning.f1code.com`. One-time setup (DNS, secrets, storage, certificate): [docs/SPEC.md](docs/SPEC.md), section 7, "Deployment".

To deploy or update, from the Mac:

```bash
git push dokku main
```

## Install the reminder on the kid's computer

Needs EndeavourOS with KDE Plasma on Wayland. Log in as the kid.

1. Install PySide6:

   ```bash
   sudo pacman -S pyside6
   ```

2. On https://easyfunlearning.f1code.com, click "Install the reminder" at the bottom of the page. Extract the zip. Keep this repo and the API token off that computer.

3. In the extracted folder, install without `sudo`. With several monitors, it asks which one shows the popup:

   ```bash
   python install.py
   ```

4. If the installer prints "KWin rule: add it by hand", follow its steps.

5. Show a sample popup:

   ```bash
   python ~/.local/share/easyfunlearning-reminder/reminder.py --test
   ```

To update, delete the old folder and repeat steps 2 to 4. The installer keeps the monitor; `--screen NAME` changes it.

Log: `journalctl --user -u easyfunlearning-reminder`

Uninstall: `README.txt` in the zip.
