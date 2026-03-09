# TODO

## Attended mode improvements

The current `--attended` mode asks for confirmation on each version before adding it to the publish queue, then publishes all approved versions without further confirmation.

Better UX: show the user what API requests will be made (summary of versions to publish) and ask for a single confirmation before starting the actual publish operations. The current per-version confirmation is tedious and doesn't add much value since the user already curated the input list.
