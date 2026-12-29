# Homebox upgrade verification

Run **Homebox Upgrade Test** manually from GitHub Actions. The optional
`source_image` input selects the image to upgrade from and defaults to this
repository's published `main` image. The workflow builds the candidate from
the selected Git ref and uses a disposable SQLite data volume for both images.

The source image is seeded through the API it exposes. The fixture creates two
collections with seven accounts, invitations, parent locations, items, tags,
attachments and a disabled notifier. The workflow then stops the source,
starts the candidate on the same volume, and checks the data through the
candidate's unified entity API. Verification compares membership, parent
locations and attachment bytes as well as the records themselves. Failures
appear in the workflow log with logs from the disposable containers.

To exercise the same commands against an isolated local upgrade, start the
source at `http://localhost:7745`, then run:

```sh
bash .github/scripts/upgrade-test/create-test-data.sh --fixture /tmp/homebox-upgrade.json
```

After replacing the source with the candidate on the same data volume, run:

```sh
python3 .github/scripts/upgrade-test/fixture.py verify --fixture /tmp/homebox-upgrade.json
```

Both commands accept `--url` when the test server uses a different origin.
