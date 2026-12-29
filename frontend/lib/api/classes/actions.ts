import { BaseAPI, route } from "../base";
import type { ActionAmountResult } from "../types/data-contracts";

export class ActionsAPI extends BaseAPI {
  ensureAssetIDs() {
    return this.http.post<void, ActionAmountResult>({
      url: route("/actions/ensure-asset-ids"),
    });
  }

  resetItemDateTimes() {
    return this.http.post<void, ActionAmountResult>({
      url: route("/actions/zero-item-time-fields"),
    });
  }

  ensureImportRefs() {
    return this.http.post<void, ActionAmountResult>({
      url: route("/actions/ensure-import-refs"),
    });
  }

  setPrimaryPhotos() {
    return this.http.post<void, ActionAmountResult>({
      url: route("/actions/set-primary-photos"),
    });
  }

  createMissingThumbnails() {
    return this.http.post<void, ActionAmountResult>({
      url: route("/actions/create-missing-thumbnails"),
    });
  }

  /** Copies a custom field's valid barcodes into items that have no product barcode. */
  copyBarcodes(field: string) {
    return this.http.post<{ field: string }, ActionAmountResult>({
      url: route("/actions/copy-barcodes"),
      body: { field },
    });
  }

  wipeInventory(options?: { wipeTags?: boolean; wipeLocations?: boolean; wipeMaintenance?: boolean }) {
    return this.http.post<
      { wipeTags?: boolean; wipeLocations?: boolean; wipeMaintenance?: boolean },
      ActionAmountResult
    >({
      url: route("/actions/wipe-inventory"),
      body: options || {},
    });
  }
}
