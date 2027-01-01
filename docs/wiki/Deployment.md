# Deployment

## Start with your computer

Open **Settings**, **This program**, and switch on **Start Cairn with this computer**. It then runs in the background after you sign in.

## Run it in a container

This works on Linux. The page only answers on its own computer, so the container has to share the host's network, and Docker Desktop on Windows and macOS doesn't do that by default.

### 1. Build the image

In the source folder:

```bash
docker build -t cairn .
```

### 2. Write the settings

```bash
cp .env.example .env
```

Open `.env` and replace the value of `CAIRN_KEY_PASSPHRASE` with a phrase of your own, at least 12 characters long.

### 3. Start it

```bash
docker run -d --name cairn --restart unless-stopped \
  --network host -v cairn-data:/data --env-file .env cairn
```

### 4. Get the sign-in link

```bash
docker exec cairn cairn sign-in
```

Open the printed link on the same computer, or through a tunnel as shown below.

## Reach it from another computer

Cairn can't be opened to the network, and there's no setting for it. An SSH tunnel works without opening a port:

```bash
ssh -N -L 8787:127.0.0.1:8787 you@your-server
```

Leave it running. Then run `cairn sign-in` on the server and open the link in your own browser.

## Use PostgreSQL

SQLite is fine for a household. Choose PostgreSQL if you already run one and want the data there.

1. Stop Cairn and make a backup: `./cairn backup before-move.zip`
2. Make an empty database and a user for it.
3. Move the data. The address is read from the input, so it doesn't show in the list of running programs:

```bash
./cairn database postgres < address.txt
```

`address.txt` holds one line, such as `postgres://cairn:PASSWORD@localhost/cairn`. Delete the file afterwards. Cairn keeps the address in the secure store.

Cairn copies everything, compares both sides, and only then switches. The SQLite file stays where it was. `./cairn database sqlite` moves the data back.

## Backups

Cairn makes one backup a day and keeps seven. Each is tested by reading it back. They're on the same disk as the data, so copy one elsewhere now and then:

```bash
./cairn backup /mnt/usb/cairn.zip
```

To restore, or to move to another computer, stop Cairn first:

```bash
./cairn restore /mnt/usb/cairn.zip
```

Keys aren't in a backup. Enter them again after a move.

## Check its health

```bash
./cairn doctor
```

```
ok       Settings  valid
ok       Data      opens
ok       History   every line matches
```

Further lines cover your AI model and the page. A line that starts with `PROBLEM` says what to do. The command ends with exit code 0 when all is well, so a monitoring script can use it. Add `--json` for output a program can read.

## Update

1. Make a backup.
2. Run `git pull` in the source folder, and build again as in [Installation](Installation).
3. Stop Cairn and start the new program.

`cairn update` installs signed releases from an address you set. None are published yet, so it stays off.
