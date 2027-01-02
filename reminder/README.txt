easyfunlearning reminder

Shows a popup when school work is due.
Needs EndeavourOS with KDE Plasma on Wayland. Log in as the kid.


INSTALL

1. Install PySide6, the first time only:

     sudo pacman -S pyside6

2. Open a terminal in this folder and run, without sudo:

     python install.py

   With several monitors, it asks which one shows the popup.

3. If it prints "KWin rule: add it by hand", follow its steps. Without the
   rule, the popup takes the keyboard from a game.

4. Show a sample popup:

     python ~/.local/share/easyfunlearning-reminder/reminder.py --test

You can delete this folder afterwards.


UPDATE

Delete the old folder and zip, download the zip again from the Today page,
extract it, and repeat steps 2 to 4. The installer keeps the monitor.


CHANGE THE MONITOR

If you deleted this folder, download the zip again from the Today page and
extract it. Open a terminal in the folder and run:

     python reminder.py --list-screens
     python install.py --screen HDMI-A-1


LOG

     journalctl --user -u easyfunlearning-reminder


UNINSTALL

1. Delete the rule "easyfunlearning reminder: no focus" in System Settings >
   Window Management > Window Rules. If it isn't listed there, delete the group
   [easyfunlearning-reminder] from ~/.config/kwinrulesrc.

2. Run:

     systemctl --user disable --now easyfunlearning-reminder
     rm ~/.config/systemd/user/easyfunlearning-reminder.service
     systemctl --user daemon-reload
     rm -r ~/.local/share/easyfunlearning-reminder ~/.config/easyfunlearning
