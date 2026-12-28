# Changelog

What changes for someone who runs the optimizer: behaviour, settings, files. The release notes on GitHub list every commit as well.

## Unreleased

- **A task can accept a result that is larger than the original** ([#23](https://github.com/miguelangel-nubla/immich-optimizer/issues/23)). The new [`accept_larger`](docs/tasks.md#accepting-a-larger-result) on a task says how much larger its result may be and still be used, as a size (`64KB`) or as a share of the original's size (`10%`). It is for tasks that do more than shrink, such as one that writes a missing date into a photo: their result was thrown away whenever it came out larger. It applies in every mode. Without it nothing changes: a result is used only when it is smaller.
- **Every result that replaces an original is checked, whatever its size.** The check (a photo or video that decodes, is not a flat colour and is not tiny next to the original) was tied to the result being smaller. It is now asked of a result that is used for being within `accept_larger` too.
- The watch folder's log line for a converted file reads `Converted file uploaded` instead of `Optimized file uploaded`: the file is not always smaller now.

## 0.5.0 (2026-12-22)

The mobile app's first sync works through the proxy with Immich 4, the optimizer checks Immich's version before it starts, and library mode got a round of fixes. Nothing to change when upgrading from 0.4.4, as long as Immich is 3.0 or newer (3.2 for library mode). Two things behave differently: until Immich answers, the proxy's port is closed and the container is not healthy; and a file whose tasks ran out of time goes to the undone folder instead of being uploaded unchanged.

- **With Immich 4, the mobile app's first sync through the proxy no longer ends in an error for an account that has albums or a partner** ([#22](https://github.com/miguelangel-nubla/immich-optimizer/issues/22)). During a sync the proxy asks Immich about converted photos itself, with the app's login. Those requests did not carry the app's name (its `User-Agent`), so Immich took them for another version of the app and wrote the session again. Immich 4 then ended the sync that was running with `could not serialize access due to concurrent update`. With a large library that happened at every attempt, so the app never finished its first sync. The device also lost its app version in Immich's list of authorized devices. Every request the proxy makes for a caller now carries the caller's `User-Agent`.
- **The optimizer reads Immich's version before it starts, in every mode, and does not start with one that is too old:** 3.0 for the proxy and watch folders, 3.2 for library mode, which until now only checked before its first search. With an Immich newer than the one the release was tested with (4.0) it starts and says so in a warning. While it runs it asks again every five minutes, and stops with the same error if Immich was replaced by one that is too old. **It waits for an Immich that is not up yet** instead of starting without it: until Immich answers, the proxy's port is closed and the container is not healthy.
- **The proxy answers `401` to an upload whose credentials Immich does not accept, before it converts anything.** The file was converted first and refused by Immich afterwards, so anyone who could reach the proxy could keep it converting. The proxy asks Immich, and remembers a credential Immich accepted for a minute; when Immich cannot say, the upload is taken as before. A shared link given in the `x-immich-share-slug` header is now passed on like the other credentials.
- **The proxy converts a file as the type its `filename` field says.** The task was chosen by the name of the file part, so an upload whose file part has another extension than its `filename` field was handled as the wrong type.
- **A watch folder tries again the files it had to leave in place.** A file that could be neither delivered nor saved to the [undone folder](docs/undone.md) (the folder was full or not writable, or the audit log could not be written) stayed in the watch folder until the optimizer restarted. It is now tried again after a minute, then after 2, 4 and so on, up to once an hour.
- **A file whose tasks ran out of time goes to the undone folder**, also when an earlier task had finished with a result that was not smaller. That result was taken as the answer and the file was uploaded unchanged, as if every task had been tried. In library mode the photo is now tagged `failed` instead of being recorded as kept.
- **Library mode does not undo a replacement when Immich does not say whether the original reached the trash** (a timeout, a reverse proxy that gave up waiting). The verified copy was deleted, although the original could still reach the trash afterwards. The copy now stays and the replacement is completed, or undone, at a later check, as after an interruption. Only a refusal from Immich undoes it at once.
- **A replacement that is undone gives the stack its cover back.** The copy is the stack's cover by then, and when it was deleted Immich made another photo of the stack the cover.
- **A second copy that is left for you to look at keeps its `review` tag, and the audit log says why it was left** (`second_copy_left`, see the [audit log](docs/audit-log.md)); the optimizer's log has it as a warning. The tag could be lost when the photo also had a convert tag: Immich settles two changes to a photo's tags in jobs that can overtake each other. The `review` and `failed` tags are now set before a convert tag is removed.
- **Uploads made while library mode was converting are checked for second copies after a restart.** The next start looked from the last entry library mode had written to the audit log, which could be newer than uploads it had not looked at yet. It now looks from the last `uploads_checked` entry, which is written at startup, before anything is converted, and once an hour after that.
- **Library mode no longer deletes, as unused, a tag that only hidden photos have** (the video of a live photo, for example). Photos in the trash already counted; photos in the locked folder still do not, because Immich does not show them to an API key.
- A photo that library mode keeps as it is under a [profile](docs/library.md#profiles) is recorded with that profile's configuration, not with the tasks file's.
- A library profile that cannot be read stops the start before the proxy or a watch folder has taken anything. In watcher mode the audit log cannot be inside the watch folder: it would be taken as a file to convert.
- **Library mode lets Immich finish reading a converted file before it copies the original's albums, shared links, stack and sidecar to it.** The copy makes Immich read the new file a second time, and when that read ended before the first, Immich never made the thumbnail: the replacement waited out `IO_LIBRARY_READY_TIMEOUT`, was undone, and the original was tagged `failed`. This was rare (seen once in the tests, and reproduced with Immich 4.0.0). The optimizer now also waits until Immich has read the copied sidecar, for at most 30 seconds, before it changes the copy's tags, so the original's `convert` tags can no longer land on the copy afterwards.
- **Library mode says why it did not convert a tagged photo.** A photo that is settled without a conversion, such as one whose type no task converts, loses its `convert` tag, and the reason was only logged at the `debug` level. It is now logged at the usual level, once. Photos that keep their tag are still only named at `debug`, because they are looked at again at every batch.
- **Library mode waits for Immich between two changes of one photo's tags.** Immich finishes a tag change in the background and loses a second one made to the same photo meanwhile. A photo tagged `convert` and `convert/<profile>` could keep one of the two after it was converted, and the tags of a converted copy were open to the same. The optimizer now makes such changes one after the other, each once Immich is done with the one before, and waits at most 30 seconds for that.
- Library mode changes a photo and a stack with the request Immich 4 documents for it (`PATCH`). Immich 4 still takes the old one (`PUT`) and Immich 5 will not. Nothing changes with Immich 3.2 or later.

## 0.4.4 (2026-12-21)

A fix for the web app with Immich 4 over plain HTTP. Nothing to change when upgrading from 0.4.3, unless a reverse proxy sits in front of the optimizer over plain HTTP (below).

- **The web app works with Immich 4 when it is opened through the proxy over plain `http://`.** Searches, edits and uploads got `403 Cross-origin request blocked`: Immich 4 refuses requests that look as if they came from another site, and the proxy made them look so. A reverse proxy in front of the optimizer over plain HTTP has to pass on the browser's `Host`, port included ([Proxy mode](docs/proxy.md)). The mobile app, API keys and HTTPS were not affected. (#20, thanks @Serraniel)
- The release image is built with Go 1.26.12, for the security fixes in its standard library, and comes with a signed build provenance attestation that `gh attestation verify` or `cosign` can check.

## 0.4.3 (2026-12-04)

Safety fixes for library mode. **Library mode now needs Immich 3.2 or later**; nothing else to change when upgrading from 0.4.2.

- **Library mode needs Immich 3.2 or later, and refuses an older one at startup.** Immich 3.0 and 3.1 ignore the tag and the paging in the asset search library mode uses, without an error: the search for tagged photos answered with the first 250 photos of the library, tagged or not, and the one-time read of the whole library stopped after those 250. Library mode now reads Immich's version before its first search and stops with an error naming both versions. An answer from the search that does not page the way Immich 3.2 does is also refused, rather than taken as the whole answer.
- **A photo is converted only if it has a convert tag when its turn comes, and still has it when the conversion is done.** Library mode reads it from Immich just before converting it, and again before it writes anything to Immich (the converted copy, or the record that the photo is kept as it is): a tag removed while the photo was being converted stops it. A photo the search for the tag returned without it being tagged is skipped with a warning. With Immich 3.0 or 3.1, untagged photos could be replaced this way. Each such replacement is in the [audit log](docs/audit-log.md), and the original is in Immich's trash until the trash is emptied.
- **The checks on a photo are made again on the photo as Immich has it right before it is replaced:** that it is the user's own, not in an external library, and in the timeline or the archive. They were made only on the listing from the start of the pass.
- Audit log entries written by a dry run (library mode had one before 0.4.0) are ignored when library mode reads the log: nothing they record happened.

## 0.4.2 (2026-11-25)

A bug fix for watch folders. Nothing to change when upgrading from 0.4.1.

- **Watch folders take files again from SFTP clients that keep the capture time.** Since 0.4.0, a file uploaded under a temporary name whose modification time was set back before it was published with a hard link (an Android sync app's `.tacitpart` files, for example) was never taken: it was only picked up by the folder scan when the optimizer restarted. It is now taken once it has not been written to for ten seconds.

## 0.4.1 (2026-11-22)

A bug fix for uploads from the web app, and new documentation on video tasks. Nothing to change when upgrading from 0.4.0.

- **A long upload from the web app no longer times out behind a reverse proxy.** The keep-alive that sends a browser from one short wait to the next never applied to the Immich web app: it was given only to requests asking for a web page. Browsers are now recognised by a header every browser adds and scripts cannot set (`Sec-Fetch-Dest`), and the redirect is a `303`, so the browser no longer sends the whole file again at each step. Browsers send that header over HTTPS only, which is how a web app behind such a reverse proxy is opened. A new end-to-end test uploads from a real Chrome.
- **Docs:** [HandBrake or ffmpeg](docs/tasks.md#video-handbrake-or-ffmpeg) for video tasks, and how to keep a video's date and location with either: neither tool keeps them by itself.

## 0.4.0 (2026-11-22)

The first stable release of the 0.4 series, and the first one that moves `:latest` to it. The program is the same as 0.4.0-beta.1. The documentation was reorganised: library mode now has a second page, [How library mode works](docs/library-details.md).

**Upgrading from 0.3 or earlier, or from immich-upload-optimizer, is not a drop-in change.** Go through the [migration guide](docs/migration.md) before you update. The points that stop a container from starting, or change what it does (some were already in the 0.3 betas):

- **`IO_MODE` has to be set.** There is no default mode.
- **Settings are named `IO_...`.** The `IUO_...` names are not read any more: a variable left at its old name is silently ignored, and an old flag stops the optimizer at startup. Settings that hold a time are durations (`90s`), not a number of seconds.
- **The container runs as user id `1001`**, not root, and needs a writable folder mounted at `/undone`.
- **Tasks files:** `{{.folder}}` is gone. The input is in `{{.src_folder}}` and the command must leave exactly one file in `{{.dst_folder}}`.
- **Only the current Immich (3.x) is supported.**

What is new since 0.3, in short:

- **Library mode** converts the assets already in Immich. You choose them in Immich with the tag `immich-optimizer/convert`; each original goes to Immich's trash only after its converted copy has everything the original had. See [docs/library.md](docs/library.md).
- **The mobile app no longer uploads converted photos again.** The proxy tells the app the checksum of each original, without keeping a database. See [docs/proxy.md](docs/proxy.md#the-mobile-app).
- **Downloads are converted back**: with the bundled profiles, an original stored as JPEG XL is downloaded as JPEG.
- **A failed conversion never uploads the original in its place.** It is kept in the undone folder, with the reason.
- **A conversion is no longer cut off** when the client disconnects or a timeout passes.
- **Every converted asset carries a marker** in Immich that records its original, and every operation is written to a persistent audit log.
- **Motion photos and HDR photos** are handled by the `motion_photos` and `gain_maps` settings of the tasks file.

The entries below, and the release notes of the v0.4.0-dev releases, have the details.

## 0.4.0-beta.1 (2026-11-22)

Changes since v0.4.0-dev.7. For what changed from 0.3.0-beta.5 to dev.7, see the release notes of the v0.4.0-dev releases.

### Fixed

- **`profile1` replaced DNG files with their thumbnail.** The tools in the image cannot develop camera RAW; given a DNG they read the small preview inside it (160x120 for the one this was found with), and that valid, much smaller JPEG XL replaced the photo. DNG is now uploaded as it is, like every other RAW format. If you used `profile1` with DNG files, look for `.jxl` assets of a few kilobytes whose original name ended in `.dng`: with library mode their originals are in Immich's trash until it is emptied.
- **`profile1` could run commands hidden in a HEIC file's metadata.** Its `heic2jxl.sh` script compared the file's `MotionPhoto` value as a number, and bash evaluates such a value as an expression. A crafted upload could run commands as the optimizer's user. The script is gone (see Changed): HEIC motion photos are now split by the optimizer, which reads that value as data only.
- **Task commands no longer receive the Immich API key.** They inherited `IO_IMMICH_API_KEY` and `IO_IMMICH_API_KEY_FILE` with the rest of the optimizer's environment, and they are the programs that parse untrusted files.
- **In the Docker image, the program and its bundled configuration belong to root**, so a conversion tool that a crafted file takes over can no longer change them.
- **The default `IO_SHUTDOWN_TIMEOUT` is 5 seconds** (was 8), so that, with the time to cancel what still runs and answer proxy clients, shutdown fits Docker's default 10 second stop timeout.
- **A converted file is checked in every mode before it replaces the original**: it must decode completely as a photo or video and not be a single flat colour. Until now only library mode checked this; in proxy and watcher mode a task that exited 0 after writing a broken file (on a full disk, for example) had that file uploaded, and the watcher then deleted the original. Such a result now fails like any conversion, and the original goes to the undone folder.
- **What a task command leaves running in the background is stopped when the command exits.** Before, it kept running, could still be writing to the output that was being uploaded, and, if it kept the output open, made the conversion count as failed after 5 seconds.
- **Library mode stops the whole program, gracefully and with an error, if it fails**, also next to proxy or watcher mode. It used to log the failure and leave the rest running, looking healthy, with every tag ignored.
- A second Ctrl-C (or SIGTERM) during shutdown ends the program at once.
- **TIFF files were never uploaded.** `caesiumclt` does not take TIFF, and no other task did, so every `.tif` and `.tiff` went to the undone folder. Both profiles now upload TIFF as it is.
- **Samsung motion photos**
  - One UI 6 JPEG motion photos were not recognised: the size Samsung declares after the video (its own trailer) was read as coming before it. They were passed to the task whole, so `drop_video` and `drop_photo` did nothing and the video was lost in the conversion.
  - The video taken out of a One UI 5 JPEG ended with Samsung's trailer.
  - Found with the Samsung and Pixel samples Immich tests with, which are all split correctly now.
- **A result tiny next to its original is refused**, in every mode: less than 1/16 of the width and of the height. Such a result is the preview inside a file, not the photo; the original is kept (undone folder, or left in Immich).
- **Watcher mode**
  - Files found by a scan (at startup, or in a folder copied or moved in) are taken only once they have not been written to for 10 seconds; before, a file still being copied could be uploaded truncated and then deleted.
  - A file overwritten while it was being converted is kept and handled again, instead of being deleted unconverted.
  - A subfolder that cannot be read, or the limit of inotify watches, no longer leaves the folders after it unwatched.
  - A file published with a hard link could be missed on a busy machine; it is now taken once it has settled.
  - A file that was still open could be taken once it had not been written to for 10 seconds (a writer stalled on a network share), uploaded truncated, and deleted. A new file is now taken only when it is closed; only one published with a hard link is taken once it has settled.
  - A new file that got the inode number of a temporary file closed shortly before could be taken while still empty.
  - A file written to while it was being converted was still uploaded, with the old content (and a marker naming a checksum the file no longer had), before the change was noticed. It is now only handled again.
  - A backlog of many thousands of files (at startup) no longer starts one waiting handler per file at once.
- **Proxy mode**
  - A request with a full address in its request line was sent to that address, with the client's credentials. Requests now always go to `IO_IMMICH_URL`.
  - An upload no longer forwards the client's `X-Immich-Checksum`, which belongs to the unconverted file.
  - The app is not told a photo is safely backed up when its converted copy is in Immich's trash and only the marker went by.
  - A player or download manager that asks for one converted download in many pieces has it fetched and converted once, not once per piece.
  - An app that retried an upload while its conversion was still running held back other uploads for as long as that conversion took, with room in the temp folder it no longer used.
  - With an Immich address that has a path (`https://host/immich`), the app's live connection (websocket) went to the address without that path, and failed.
  - The check for room in the temp folder counted an upload still arriving as if its request were already on disk, and an upload without a size (chunked) as nothing, so several could together still fill the disk. An upload of unknown size is now taken on only when no other one is arriving.
  - Looking up a new upload's marker for the app's live connection could hold Immich's messages, its pings among them, for up to 30 seconds and make the app's connection drop; it now gives up after 5.
  - An asset going to the trash during sync was looked up again although its hidden entry had already been sent in the same stream.
  - `IO_TASKS_CONCURRENCY=1` is now also respected for converted downloads (it was raised to 2).
  - A converted download still being sent at shutdown left its temporary files behind.
- **Library mode**
  - A second copy was trashed against another user's conversion that this user could see through partner sharing or a shared album.
  - When Immich applied the move to the trash but its answer was lost, the verified copy was deleted, leaving the photo only in the trash.
  - Uploads made while library mode was not listening (stopped, disconnected, or a burst) are now checked for second copies.
  - After a failed write of the audit log, library mode stopped for good; it now goes on once the log can be written again.
  - An audit log entry written after a failed or interrupted write (a full disk, a crash) was joined to the broken line and lost; it now starts on a line of its own.
  - Second copies are found also when the default tasks file has no task for their type.
  - Two different API keys of the same user worked on the same assets at the same time, which could leave a photo only in the trash. The program now stops at startup with an error naming the user.
  - Albums, shared links, people and comments added to the original while it was being replaced (a conversion can take long) were lost with it: the original is now checked once more for them before it goes to the trash, and if anything was added it stays and is converted at a later pass.
  - An interrupted replacement could lose work: when the original had been restored from the trash, the verified copy was deleted with everything added to it since; when the person had trashed the original of a copy that was never verified, that copy was kept as if it were complete. The copy is now marked `verified` before the original goes to the trash, a verified copy is never deleted, and every case that cannot be completed as planned keeps both and tags the copy `immich-optimizer/review`.
  - Immich can apply the tags of the copied sidecar to the new asset late; a `convert` tag arriving that way made the copy be converted again. It is now removed from the copy as well.
  - A copy uploaded right before an interruption, before the audit log recorded its upload, was never found again and stayed in the timeline. The next start now looks for it among the recent uploads.

### Changed

- **A task whose result is not smaller hands the file to the next matching task**, instead of ending there with the original. The first task that makes the file smaller is used; if none does, the original is uploaded as before. A task with an empty command is always the last one tried. With `profile1`, a PNG that lossy JPEG XL makes bigger is now tried with caesium. Download tasks are not affected: the first that works is used, whatever its size.
- **New `gain_maps` setting in the tasks file** for HDR photos (a JPEG with a gain map, Ultra HDR), like `motion_photos`: `keep` (default: the task gets the file as it is), `drop` (only the ordinary photo, done with ExifTool) or `skip` (the task is not used for HDR photos, the next matching one is). The bundled profiles are unchanged. See "HDR photos" in docs/tasks.md.
- **HEIC, HEIF and AVIF motion photos are split by the optimizer**, like JPEG ones: `motion_photos` (`drop_video`, `drop_photo`) now applies to them before the task runs. The video is taken out of the file's `mpvd` box as it is; removing it from the photo is done with ExifTool (in the Docker image), and the result is checked to be a HEIF file without the video. Samsung's own index of the video (a `sefd` box) is turned into an empty `free` box, so nothing in the photo points at a video that is gone. Library mode also recognises these motion photos, so one is never converted as a whole.
- **`profile1` converts HEIC with two commands in `tasks.yaml`** (vips, then ExifTool for the EXIF) instead of the `heic2jxl.sh` script, which handled motion photos itself. With `motion_photos: keep` its HEIC task now converts the photo as it does for JPEG (the video does not survive the conversion, and the result does not claim one) instead of passing the file through; use `keep` on a passthrough task to keep a motion photo whole, as for JPEG. The profile's configuration fingerprint (`config.sha256` in the marker) changes.
- **Settings that cannot be read are refused at startup.** `IO_PROXY_CONVERT_UPLOADS=maybe` used to mean `false`, and `IO_TASKS_CONCURRENCY=abc` 0. `IO_LIBRARY_READY_TIMEOUT=0` is refused instead of meaning 10 minutes, and several API keys in watcher mode alone (which uploads for one user) are refused instead of all but the first being ignored. On/off settings take `true`/`false`, `yes`/`no`, `on`/`off` or `1`/`0`. An unknown `IO_LOG_LEVEL` is refused instead of meaning `info`.
- **A task that exits 0 without leaving exactly one file with content** counts as failed, so the next matching task is tried.
- On shutdown with several modes, proxy and watcher stop taking work at once, and all modes share one `IO_SHUTDOWN_TIMEOUT`.
- Library mode reads the whole library with Immich's current search instead of the one Immich will remove in version 4.
- Built with Go 1.26.11 (security fixes in the standard library).
- **Releases**: published only from `v*` tags, and only after the full CI (lint, tests, profile and end-to-end tests) passes on the tagged commit. GitHub Actions are pinned by commit, the image's base images by digest, and the downloaded tools (caesium-clt, ExifTool) are checked against their SHA-256.
- **Only the current Immich (3.x) is supported.** Uploads no longer send `deviceAssetId` and `deviceId`, which Immich 1.x and 2.x required and 3.x ignores.
