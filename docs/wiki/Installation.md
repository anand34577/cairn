# Installation

There are no ready-made downloads yet, so you build Cairn from its source. It takes one command and a minute or two.

## What you need

| Program | Version | Check it with | You should see |
| --- | --- | --- | --- |
| Git | any recent one | `git --version` | `git version 2…` |
| Go | 1.26 or later | `go version` | `go version go1.26…` |

Get Go from [go.dev/dl](https://go.dev/dl/). You don't need Node: the web page is already built and part of the source.

## Build it

### 1. Get the source

```bash
git clone https://github.com/anand34577/cairn.git
cd cairn
```

### 2. Build the program

Linux and macOS:

```bash
go build -trimpath -ldflags="-s -w" -o cairn ./cmd/cairn
```

Windows (PowerShell):

```powershell
go build -trimpath -ldflags="-s -w" -o cairn.exe ./cmd/cairn
```

The command prints nothing when it works, apart from downloads the first time. You now have one file, `cairn` or `cairn.exe`. You can move it anywhere.

### 3. Check it

```bash
./cairn version
```

You should see a line that begins with `Cairn 0.1.0`. On Windows, type `.\cairn.exe version`.

Next: [Getting started](Getting-Started).

## Linux without a desktop

Keys normally go in the Secret Service of the desktop. A server often has none. Set a passphrase of at least 12 characters before you start, and Cairn keeps the keys in an encrypted file:

```bash
export CAIRN_KEY_PASSPHRASE="a long phrase you will not forget"
```

Keep a copy of the phrase. Without it, nobody can read the saved keys, and you'd have to enter them again.

## Where Cairn keeps its files

| | Settings | Data |
| --- | --- | --- |
| Windows | `%APPDATA%\Cairn\` | `%LOCALAPPDATA%\Cairn\` |
| macOS | `~/Library/Application Support/cairn/` | `~/.local/share/cairn/` |
| Linux | `~/.config/cairn/` | `~/.local/share/cairn/` |

To keep everything in one place, set `CAIRN_HOME` to a folder.

## Remove it

Delete the program and the two folders above. Keys are separate. Remove each AI model and service on the page first, which deletes its key too.
