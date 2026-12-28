## rszpatch
Update user, pfb and scn crcs

Updates stale class CRCs in MH Wilds `.user`, `.pfb` and `.scn` files.

    rszpatch -rsz rszmhwilds.json [-n] [-o folder | -inplace] <file or folder>...

Get `rszmhwilds.json` for your game version (for example from the REasy
repository, `resources/data/dumps`).

References to other files hold a CRC and no data, and are always patched.

Stored data with a different CRC is left alone unless you add `-data`. The file
is then patched only if all its data reads cleanly with the current layout. That
is strong evidence, not proof: a field whose meaning changed but kept its size
would pass. Test such files in game.

Build: `go build`
