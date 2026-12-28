<script setup lang="ts">
  import { definePreviewViewer } from "~/lib/attachments/async-viewer";
  import { Button } from "~/components/ui/button";
  import {
    ATTACHMENT_HEAD_BYTES,
    ATTACHMENT_TAIL_BYTES,
    hashAttachment,
    readAttachment,
    readAttachmentRange,
  } from "~/lib/attachments/preview-bytes";
  import {
    classifyZipDirectory,
    isoMediaType,
    zipDirectory,
    zipPreviewFormat,
  } from "~/lib/attachments/preview-containers";
  import {
    broadcomTrailerLengths,
    detectAttachmentSignature,
    isRaspberryPiRawJpeg,
    type PreviewFormat,
  } from "~/lib/attachments/preview-formats";
  import {
    attachmentDecoderClient,
    PreviewDecoderUnavailable,
    attachmentPreviewLimits,
  } from "~/lib/attachments/decoder-client";
  import AttachmentEmbeddedMetadata from "./AttachmentEmbeddedMetadata.vue";
  import { isLinuxPackage, readLinuxPackage } from "~/lib/attachments/package-preview";
  import type { EmbeddedMetadata } from "~/decoders/parsers/metadata";
  import type { DecodedPreview } from "~/decoders/parsers/types";
  const PdfViewer = definePreviewViewer(() => import("./PdfViewer.vue"));
  const DecodedAttachment = definePreviewViewer(() => import("./DecodedAttachment.vue"));

  const props = defineProps<{
    source: string;
    title: string;
    filename?: string;
    originalFilename?: string | null;
    mimeType?: string;
    kind: PreviewFormat;
    showPreview?: boolean;
    autoPreview?: boolean;
    autoRaster?: boolean;
    thumbnailSrc?: string;
    open?: boolean;
    embeddedMetadata?: EmbeddedMetadata;
  }>();
  const emit = defineEmits<{ detected: [format: PreviewFormat | "cfb"]; imageDecoded: [] }>();
  const auth = useAuthContext();
  const preferences = useViewPreferences();
  const compact = () => matchMedia("(max-width: 640px), (pointer: coarse)").matches;
  const detected = ref<string>();
  const needsImageDecoder = computed(() => ["raw", "tiff", "heif", "jxl", "avif"].includes(detected.value ?? ""));
  const type = ref("");
  const size = ref<number>();
  const rows = shallowRef<string[]>([]);
  const offset = ref(0);
  const jump = ref<number | "">(0);
  const inspect = ref(Boolean(props.open));
  const busy = ref(false);
  const hashBusy = ref(false);
  const problem = ref(false);
  const reloadNeeded = ref(false);
  const imageFallback = ref(0);
  const infoProblem = ref(false);
  const hashed = ref("");
  const progress = ref(0);
  const result = shallowRef<DecodedPreview & { pages?: number }>();
  const mediaURL = ref("");
  const mediaKind = ref<"audio" | "image" | "video" | "pdf">();
  const waveform = ref("");
  const mediaMetadata = ref("");
  const fileMetadata = shallowRef<EmbeddedMetadata>();
  const metadata = computed(() => props.embeddedMetadata ?? fileMetadata.value);
  const page = ref(0);
  const active = shallowRef<AbortController>();
  let previewBytes: Uint8Array | undefined;
  let decoder: ReturnType<typeof attachmentDecoderClient> | undefined;
  let format: PreviewFormat = props.kind;
  let leading: Uint8Array | undefined;
  let validity = 0;
  let metadataVersion = 0;
  const HEX_WINDOW = 256;
  const formatted = (value: number) => value.toLocaleString();

  function revokeMedia() {
    if (mediaURL.value) URL.revokeObjectURL(mediaURL.value);
    mediaURL.value = "";
  }

  function cancel() {
    validity++;
    metadataVersion++;
    active.value?.abort();
    fileMetadata.value = undefined;
    revokeMedia();
    result.value = undefined;
    previewBytes = undefined;
    decoder = undefined;
    leading = undefined;
    rows.value = [];
    detected.value = undefined;
    size.value = undefined;
    busy.value = false;
    hashBusy.value = false;
    problem.value = false;
    reloadNeeded.value = false;
    infoProblem.value = false;
    hashed.value = "";
    progress.value = 0;
    waveform.value = "";
    mediaMetadata.value = "";
    page.value = 0;
    offset.value = 0;
    jump.value = 0;
  }

  function dump(bytes: Uint8Array, start: number) {
    const lines = [];
    for (let index = 0; index < bytes.length; index += 16) {
      const columns = [...bytes.subarray(index, index + 16)];
      const address = (start + index).toString(16).padStart(8, "0");
      const hex = columns
        .map(byte => byte.toString(16).padStart(2, "0"))
        .join(" ")
        .padEnd(47);
      const ascii = columns.map(byte => (byte >= 32 && byte < 127 ? String.fromCharCode(byte) : ".")).join("");
      lines.push(`${address}  ${hex}  |${ascii}|`);
    }
    rows.value = lines;
  }

  async function identify() {
    const signal = active.value!.signal;
    const generation = validity;
    try {
      const prefix = await readAttachmentRange(
        props.source,
        signal,
        isLinuxPackage(props.kind) ? 128 : ATTACHMENT_HEAD_BYTES,
        0
      );
      signal.throwIfAborted();
      size.value = prefix.total;
      type.value = prefix.mimeType;
      leading = prefix.bytes;
      dump(leading.subarray(0, HEX_WINDOW), 0);
      const found = detectAttachmentSignature(leading, prefix.total === leading.length ? leading : undefined);
      const signature = props.kind === "text" && found !== "cfb" && found !== "zip-container" ? undefined : found;
      let tail;
      if (
        prefix.total !== undefined &&
        prefix.total > leading.length &&
        (signature === "zip-container" || signature === "bmff" || !signature)
      ) {
        tail = await readAttachmentRange(props.source, signal, ATTACHMENT_TAIL_BYTES);
        signal.throwIfAborted();
      }
      if (
        signature === "image" &&
        leading[0] === 0xff &&
        leading[1] === 0xd8 &&
        /raspberry pi|rp_(?:imx|ov|testc)|(?:imx477|ov5647)/i.test(new TextDecoder().decode(leading)) &&
        prefix.total !== undefined
      ) {
        format = "image";
        for (const length of broadcomTrailerLengths) {
          const offset = prefix.total - length;
          if (offset < 2) continue;
          const marker =
            offset + 4 <= leading.length
              ? leading.subarray(offset, offset + 4)
              : (await readAttachmentRange(props.source, signal, 4, offset)).bytes;
          if (new TextDecoder().decode(marker) === "BRCM") {
            format = "raw";
            break;
          }
        }
      } else if (signature === "zip-container") {
        const directory = await zipDirectory(props.source, signal, tail ?? prefix);
        format = (directory && classifyZipDirectory(directory)) ?? zipPreviewFormat(props.kind);
      } else if (signature === "cfb") {
        format = props.kind;
      } else if (signature === "bmff") {
        format = isoMediaType(leading) ?? (tail && isoMediaType(tail.bytes)) ?? props.kind;
      } else {
        format =
          signature ??
          (tail ? (detectAttachmentSignature(new Uint8Array(), tail.bytes) as PreviewFormat | undefined) : undefined) ??
          props.kind;
      }
      signal.throwIfAborted();
      detected.value = signature === "cfb" ? "CFB" : format;
      emit("detected", signature === "cfb" ? "cfb" : format);
      if (["image", "heif", "avif"].includes(format) && !isRaspberryPiRawJpeg(leading)) void readPhotoMetadata(signal);
    } catch {
      if (generation === validity) {
        infoProblem.value = true;
        emit("detected", props.kind);
      }
    }
  }

  let identifying: Promise<void> | undefined;
  watch(
    [() => props.source, () => props.kind],
    ([source, kind]) => {
      cancel();
      inspect.value = Boolean(props.open);
      if (!source) return;
      const controller = new AbortController();
      active.value = controller;
      format = kind;
      imageFallback.value = 0;
      identifying =
        props.autoPreview || props.showPreview || inspect.value || kind !== "binary" ? identify() : undefined;
      if (props.autoPreview) {
        void identifying?.then(() => {
          if (!controller.signal.aborted && (detected.value ?? kind) !== "binary") return loadPreview();
        });
      }
    },
    { immediate: true, flush: "sync" }
  );
  watch([() => auth.sessionVersion, () => preferences.value.collectionId], cancel, { flush: "sync" });
  onBeforeUnmount(cancel);

  function toggleInspect() {
    inspect.value = !inspect.value;
    if (inspect.value && active.value && !active.value.signal.aborted) identifying ??= identify();
  }

  async function windowAt(next: number) {
    if (next < 0 || !Number.isSafeInteger(next) || next >= (size.value ?? 0)) return;
    const signal = active.value!.signal;
    try {
      const bytes =
        leading && next + HEX_WINDOW <= leading.length
          ? leading.subarray(next, next + HEX_WINDOW)
          : (await readAttachmentRange(props.source, signal, HEX_WINDOW, next)).bytes;
      signal.throwIfAborted();
      if (!bytes.length) return;
      offset.value = next;
      jump.value = next;
      dump(bytes, next);
    } catch {
      if (!signal.aborted) infoProblem.value = true;
    }
  }

  async function calculate() {
    if (hashBusy.value || !active.value) return;
    const signal = active.value.signal;
    hashBusy.value = true;
    progress.value = 0;
    try {
      const sum = await hashAttachment(props.source, signal, bytes => {
        if (!signal.aborted) progress.value = bytes;
      });
      signal.throwIfAborted();
      hashed.value = sum;
    } catch {
      if (!signal.aborted) infoProblem.value = true;
    } finally {
      if (!signal.aborted) hashBusy.value = false;
    }
  }

  function mediaType(bytes: Uint8Array, media: "image" | "audio" | "video") {
    const header = new TextDecoder().decode(bytes.subarray(0, 16));
    const file = (props.filename ?? props.title).split(".").at(-1)?.toLowerCase() ?? "";
    if (media === "audio") {
      if (header.startsWith("OggS")) return "audio/ogg";
      if (header.startsWith("fLaC")) return "audio/flac";
      if (header.startsWith("RIFF")) return "audio/wav";
      if (header.slice(4, 8) === "ftyp" || file === "m4a") return "audio/mp4";
      return "audio/mpeg";
    }
    if (media === "video") {
      if (header.startsWith("OggS")) return "video/ogg";
      if (file === "webm") return "video/webm";
      return "video/mp4";
    }
    if (bytes[0] === 0x89 && header.slice(1, 4) === "PNG") return "image/png";
    if (bytes[0] === 0xff && bytes[1] === 0xd8) return "image/jpeg";
    if (header.startsWith("GIF8")) return "image/gif";
    if (header.startsWith("RIFF") && header.slice(8, 12) === "WEBP") return "image/webp";
    if (
      file === "svg" ||
      type.value === "image/svg+xml" ||
      /^\s*(?:<\?xml[^?]*\?>\s*)?<(?:[\w.-]+:)?svg[\s/>]/.test(new TextDecoder().decode(bytes.subarray(0, 4096)))
    )
      return "image/svg+xml";
    if (header.startsWith("BM")) return "image/bmp";
    return "image/x-icon";
  }

  async function showWave(event: Event) {
    const bytes = previewBytes;
    const signal = active.value?.signal;
    const media = event.target as HTMLAudioElement;
    const seconds = compact() ? 45 : 120;
    if (
      !bytes ||
      !signal ||
      signal.aborted ||
      !Number.isFinite(media.duration) ||
      media.duration > seconds ||
      bytes.length > 8 * 1024 * 1024
    )
      return;
    let context: AudioContext | undefined;
    const close = () => {
      if (context && context.state !== "closed") void context.close().catch(() => {});
    };
    signal.addEventListener("abort", close, { once: true });
    try {
      context = new AudioContext();
      const audio = await context.decodeAudioData(Uint8Array.from(bytes).buffer);
      if (signal.aborted) return;
      const data = audio.getChannelData(0);
      const interval = Math.max(1, Math.floor(data.length / 128));
      const peaks = Array.from({ length: 128 }, (_, index) => {
        let peak = 0;
        for (let i = index * interval; i < Math.min(data.length, (index + 1) * interval); i += 4)
          peak = Math.max(peak, Math.abs(data[i]!));
        return peak;
      });
      waveform.value = peaks.map((value, index) => `M${index},${16 - value * 15}V${16 + value * 15}`).join(" ");
      mediaMetadata.value = `${audio.duration.toFixed(1)} s · ${audio.sampleRate} Hz · ${audio.numberOfChannels} ch`;
    } catch {
      // Browser playback remains available if PCM decoding is unsupported.
    } finally {
      signal.removeEventListener("abort", close);
      close();
    }
  }

  function nativeRasterFailed() {
    imageFallback.value++;
    if (imageFallback.value === 1) void loadPreview();
  }

  async function readPhotoMetadata(signal: AbortSignal, input?: Uint8Array) {
    const version = ++metadataVersion;
    try {
      let bytes = input ?? leading;
      if (!bytes) return;
      const cap = 1024 * 1024;
      // Native photo playback does not wait on the metadata worker.
      if (!input && size.value !== undefined && bytes.length < Math.min(size.value, cap)) {
        bytes = (await readAttachmentRange(props.source, signal, cap, 0)).bytes;
      }
      signal.throwIfAborted();
      decoder ??= attachmentDecoderClient(useAppBase(), attachmentPreviewLimits(compact()), signal);
      const value = await decoder.metadata("photo", bytes);
      if (!signal.aborted && version === metadataVersion && value) fileMetadata.value = value;
    } catch {
      // The photo remains available when its optional tags cannot be read.
    }
  }

  async function readAudioMetadata(signal: AbortSignal, bytes: Uint8Array) {
    try {
      decoder ??= attachmentDecoderClient(useAppBase(), attachmentPreviewLimits(compact()), signal);
      const value = await decoder.metadata("audio", bytes);
      if (!signal.aborted && value) fileMetadata.value = value;
    } catch {
      // Tag parsing is independent of audio playback.
    }
  }

  async function loadPreview(next = 0) {
    if (busy.value || !active.value) return;
    const signal = active.value.signal;
    busy.value = true;
    problem.value = false;
    try {
      await identifying;
      signal.throwIfAborted();
      const limits = attachmentPreviewLimits(compact());
      if (isLinuxPackage(format)) {
        const packageFormat = format;
        const input = await readLinuxPackage(
          packageFormat,
          async (length, start) => (await readAttachmentRange(props.source, signal, length, start)).bytes,
          leading
        );
        signal.throwIfAborted();
        decoder ??= attachmentDecoderClient(useAppBase(), limits, signal);
        const preview = await decoder.decode(packageFormat, input);
        if (!signal.aborted) {
          fileMetadata.value = preview.metadata;
          result.value = preview;
          detected.value = preview.format;
        }
        return;
      }
      if (size.value !== undefined && size.value > limits.input && format !== "dmg")
        throw new Error("Input exceeds preview limit");
      const bytes = (previewBytes ??=
        format === "dmg"
          ? (await readAttachmentRange(props.source, signal, 512)).bytes
          : await readAttachment(props.source, signal, limits.input));
      signal.throwIfAborted();
      const signature = detectAttachmentSignature(bytes.subarray(0, ATTACHMENT_HEAD_BYTES), bytes.subarray(-512));
      if (props.kind === "text" && signature !== "cfb" && signature !== "zip-container") format = "text";
      else if (isRaspberryPiRawJpeg(bytes) || (props.kind === "raw" && signature === "image")) format = "raw";
      else if (signature === "bmff") format = isoMediaType(bytes) ?? format;
      else if (signature === "zip-container") {
        format = zipPreviewFormat(format);
      } else if (signature === "cfb") {
        if (!["doc", "sheet", "ppt", "msg", "msi"].includes(format)) format = "doc";
      } else if (signature) format = signature === "tiff" && props.kind === "raw" ? "raw" : signature;
      if (format === "audio" || format === "image" || format === "video" || format === "pdf") {
        const mime = format === "pdf" ? "application/pdf" : mediaType(bytes, format);
        mediaKind.value = format;
        revokeMedia();
        mediaURL.value = URL.createObjectURL(new Blob([Uint8Array.from(bytes)], { type: mime }));
        if (format === "audio") void readAudioMetadata(signal, bytes);
        if (format === "image" && !fileMetadata.value) void readPhotoMetadata(signal, bytes);
        return;
      }

      decoder ??= attachmentDecoderClient(useAppBase(), limits, signal);
      const preview = await decoder.decode(format, bytes, next);
      signal.throwIfAborted();
      result.value = preview;
      if (preview.metadata) fileMetadata.value = preview.metadata;
      if (preview.image) {
        emit("imageDecoded");
        if (
          next === 0 &&
          ["tiff", "raw", "heif", "avif"].includes(format) &&
          !fileMetadata.value &&
          (format !== "raw" || /\.dng$/i.test(props.filename ?? props.title))
        )
          void readPhotoMetadata(signal, bytes);
      }
      page.value = next;
      detected.value = preview.format;
    } catch (error) {
      if (!signal.aborted) {
        problem.value = true;
        reloadNeeded.value = error instanceof PreviewDecoderUnavailable;
      }
    } finally {
      if (!signal.aborted) busy.value = false;
    }
  }
</script>

<template>
  <div class="min-h-0 overflow-auto px-1">
    <div class="flex flex-wrap gap-2">
      <Button
        v-if="
          !autoPreview &&
          (showPreview || needsImageDecoder) &&
          (!autoRaster || imageFallback > 0) &&
          !result &&
          !mediaURL
        "
        variant="outline"
        :disabled="busy"
        @click="loadPreview()"
      >
        {{ $t(busy ? "components.item.attachment_preview.loading" : "components.item.attachment_preview.load") }}
      </Button>
      <Button variant="outline" :aria-expanded="inspect" @click="toggleInspect">
        {{ $t("components.item.attachment_preview.inspect") }}
      </Button>
    </div>
    <p v-if="autoPreview && busy && !result && !mediaURL" role="status" class="my-2 text-sm">
      {{ $t("components.item.attachment_preview.loading") }}
    </p>
    <p v-if="problem" role="status" class="my-2 text-sm">
      {{
        $t(
          reloadNeeded ? "components.item.attachment_preview.reload" : "components.item.attachment_preview.unavailable"
        )
      }}
    </p>
    <img
      v-if="autoRaster && !result && imageFallback < (thumbnailSrc ? 2 : 1)"
      :src="imageFallback === 0 ? source : thumbnailSrc"
      :alt="title"
      class="mx-auto max-h-[55svh] max-w-full object-contain"
      @error="nativeRasterFailed"
    />
    <div v-if="inspect" class="my-2 space-y-2 rounded border p-3 text-sm">
      <dl class="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
        <dt>{{ $t("components.item.attachment_preview.name") }}</dt>
        <dd class="break-all">{{ title }}</dd>
        <template v-if="originalFilename !== undefined">
          <dt>{{ $t("attachment_catalog.filename") }}</dt>
          <dd class="break-all">{{ originalFilename ?? $t("attachment_catalog.filename_unknown") }}</dd>
        </template>
        <dt>{{ $t("components.item.attachment_preview.type") }}</dt>
        <dd>{{ type || mimeType || "—" }}</dd>
        <dt>{{ $t("components.item.attachment_preview.detected") }}</dt>
        <dd>{{ detected?.toUpperCase() || "—" }}</dd>
        <dt>{{ $t("components.item.attachment_preview.size") }}</dt>
        <dd>
          {{
            size === undefined
              ? "—"
              : $t("components.item.attachment_preview.bytes", {
                  bytes: formatted(size),
                })
          }}
        </dd>
      </dl>
      <p v-if="infoProblem" role="status">
        {{ $t("components.item.attachment_preview.read_failed") }}
      </p>
      <div v-if="rows.length" class="space-y-1">
        <pre
          class="overflow-auto rounded bg-muted p-2 text-xs"
          :aria-label="$t('components.item.attachment_preview.hex')"
          >{{ rows.join("\n") }}</pre>
        <div class="flex flex-wrap items-center gap-2">
          <label class="flex items-center gap-1">
            {{ $t("components.item.attachment_preview.offset") }}
            <input
              v-model.number="jump"
              class="w-32 rounded border bg-background p-1"
              type="number"
              min="0"
              :max="Math.max(0, (size ?? 1) - 1)"
            />
          </label>
          <Button variant="outline" size="sm" :disabled="jump === ''" @click="windowAt(Number(jump))">{{
            $t("components.item.attachment_preview.jump")
          }}</Button>
          <Button variant="outline" size="sm" :disabled="offset === 0" @click="windowAt(offset - HEX_WINDOW)">{{
            $t("components.item.attachment_preview.previous")
          }}</Button>
          <Button
            variant="outline"
            size="sm"
            :disabled="offset + HEX_WINDOW >= (size ?? 0)"
            @click="windowAt(offset + HEX_WINDOW)"
            >{{ $t("components.item.attachment_preview.next") }}</Button
          >
        </div>
      </div>
      <div class="space-y-1">
        <Button
          v-if="autoPreview && detected === 'binary' && !result && !mediaURL"
          variant="outline"
          size="sm"
          :disabled="busy"
          @click="loadPreview()"
        >
          {{ $t("components.item.attachment_preview.load") }}
        </Button>
        <Button variant="outline" size="sm" :disabled="hashBusy" @click="calculate">{{
          $t("components.item.attachment_preview.hash")
        }}</Button>
        <p v-if="hashBusy" role="status">
          {{
            $t("components.item.attachment_preview.bytes", {
              bytes: formatted(progress),
            })
          }}
        </p>
        <output v-if="hashed" class="block break-all font-mono">{{ hashed }}</output>
      </div>
    </div>
    <AttachmentEmbeddedMetadata
      v-if="metadata"
      :metadata="metadata"
      :open="['deb', 'rpm', 'exe', 'msi', 'pkg'].includes(detected ?? kind)"
    />
    <div v-if="mediaURL" class="my-2 space-y-2">
      <img
        v-if="mediaKind === 'image'"
        :src="mediaURL"
        :alt="title"
        class="mx-auto max-h-[65svh] max-w-full object-contain"
      />
      <PdfViewer v-else-if="mediaKind === 'pdf'" :key="mediaURL" :src="mediaURL" @metadata="fileMetadata = $event" />
      <!-- eslint-disable-next-line vuejs-accessibility/media-has-caption -->
      <video v-else-if="mediaKind === 'video'" :src="mediaURL" class="mx-auto max-h-[65svh]" controls playsinline />
      <!-- eslint-disable-next-line vuejs-accessibility/media-has-caption -->
      <audio v-else :src="mediaURL" controls preload="metadata" class="w-full" @loadedmetadata="showWave" />
      <svg v-if="waveform" class="h-20 w-full" viewBox="0 0 128 32" preserveAspectRatio="none" aria-hidden="true">
        <path :d="waveform" fill="none" stroke="currentColor" stroke-width="0.5" />
      </svg>
      <p v-if="mediaMetadata" class="text-sm">{{ mediaMetadata }}</p>
    </div>
    <div v-if="result" class="my-2">
      <div v-if="(result.pages ?? 0) > 1" class="mb-2 flex items-center gap-2">
        <Button variant="outline" size="sm" :disabled="busy || page === 0" @click="loadPreview(page - 1)">{{
          $t("components.item.attachment_preview.previous")
        }}</Button>
        <span>{{ page + 1 }} / {{ result.pages }}</span>
        <Button
          variant="outline"
          size="sm"
          :disabled="busy || page + 1 >= (result.pages ?? 0)"
          @click="loadPreview(page + 1)"
          >{{ $t("components.item.attachment_preview.next") }}</Button
        >
      </div>
      <DecodedAttachment :result="result" :title="title" />
    </div>
  </div>
</template>
