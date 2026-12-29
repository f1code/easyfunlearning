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

2. Copy `install.py`, `reminder.py` and `logic.py` from `reminder/` into one folder there. Keep this repo and the API token off that computer.

3. In that folder, find the second monitor's name, then install without `sudo`:

   ```bash
   python reminder.py --list-screens
   python install.py --screen HDMI-A-1
   ```

4. If the installer prints "KWin rule: add it by hand", follow its steps.

5. Show a sample popup:

   ```bash
   python ~/.local/share/easyfunlearning-reminder/reminder.py --test
   ```

To update, repeat steps 2 to 4. Always pass `--screen`: the installer overwrites the config.

Log: `journalctl --user -u easyfunlearning-reminder`

Uninstall: [docs/SPEC.md](docs/SPEC.md), section 8, "Installer".
