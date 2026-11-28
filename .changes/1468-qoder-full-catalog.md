### Features
- **qoder**: Fetch the account's full COSY-signed model catalog on `/v1/models` and in the dashboard instead of shipping only static aliases. IDE-hidden (`enable:false`) keys stay routable, and Qoder's own `is_free` flag now reaches the dashboard Free badge without a `-free` id suffix.

- Fork adaptation: omitted `qoder_catalog_display_test.go` and display-name alias deduplication loop in `qoder_catalog.go` (requires upstream PR #1274 `QoderAdvertisedID` helper absent in `bagah-router`); all `enable:false` hidden catalog entries, `Hidden`, and `IsFree` fields and model-caps/UI changes are included.
