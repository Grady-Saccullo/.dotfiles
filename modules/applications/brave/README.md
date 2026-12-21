# `brave` — Brave from the Homebrew cask, with its extensions

`applications.brave.enable` installs the `brave-browser` cask (nixpkgs dropped the package on
2026-11-03) and installs Dark Reader, YouTube Dislike and every enabled
`browser.extensions.chromium` entry (`modules/browser`).

## Where the extensions go

Each extension is a file `<id>.json` that tells Brave to install it from the Chrome Web Store. Every
switch copies them, as root, into the folder Chromium reads for all users on a Mac:

    /Library/Application Support/Google/Chrome/External Extensions

The path says Google Chrome because Chromium hard-codes it on macOS, and Brave does not change it.
Google Chrome, or any other Chromium browser that keeps that path, installs the same extensions.

They used to go to Brave's own folder,
`~/Library/Application Support/BraveSoftware/Brave-Browser/External Extensions`, through
home-manager. macOS protects that folder as Brave's data: a switch can write there only while
the terminal it runs in holds Full Disk Access. When the terminal lost that grant (for example to a
new signing certificate, see `modules/codesign`), home-manager stopped at those links on every switch
and applied nothing after them. The system-wide folder belongs to root, not to any app, so nothing
has to be granted.

`install-extensions.sh` lists the ids it copied in `.installed-by-nix` in the same folder, and
deletes an extension's file once it leaves the list. Brave then uninstalls that extension on its
next start. Files that someone else put in the folder are left alone. Turning `applications.brave`
off leaves the folder as it is.

## Moving from the old folder

The first switch with this version asks home-manager to remove the old links in Brave's folder.
Without Full Disk Access for the terminal, `rm` reports `Operation not permitted` three times and
the switch carries on. The links stay, which is harmless: Brave keeps each extension while either
folder lists it, so nothing is uninstalled or loses its settings. Once the old home-manager
generation is garbage-collected they point nowhere, and Brave skips them. To remove them, delete
that old `External Extensions` folder from a terminal that has Full Disk Access.
