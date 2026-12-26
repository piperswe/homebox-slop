<template>
  <svg
    v-if="viewBox && outlines.length"
    class="pointer-events-none absolute inset-0 size-full overflow-hidden rounded-[inherit]"
    :viewBox="viewBox"
    :preserveAspectRatio="fit"
    aria-hidden="true"
    data-testid="scan-outlines"
  >
    <polygon
      v-for="(points, index) in outlines"
      :key="index"
      :points="points"
      class="fill-none [filter:drop-shadow(0_0_1px_black)]"
      :class="display?.status === 'read' ? 'stroke-emerald-400' : 'stroke-amber-400'"
      stroke-width="2"
      vector-effect="non-scaling-stroke"
    />
  </svg>
  <Teleport :to="statusTarget ?? 'body'" :disabled="!statusTarget">
    <div
      role="status"
      class="pointer-events-none absolute left-3 max-w-[calc(100%-1.5rem)]"
      :class="fullScreen && !statusTarget ? 'top-1/4' : 'top-3'"
      data-testid="scan-feedback"
      :data-status="display?.status"
    >
      <span v-if="display" class="inline-block rounded-md bg-black/85 px-2.5 py-1 text-sm font-medium text-white">
        {{ t(`scanner.feedback.${display.status}`) }}
      </span>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
  import { computed, ref, shallowRef, watch } from "vue";
  import { useI18n } from "vue-i18n";
  import { FEEDBACK_TIMEOUT_MS, updateScanFeedback, type ScanFeedback } from "~~/lib/scan/feedback";
  import { hasBarcodeArea, type ScanFrame } from "~~/lib/scan/result";

  const props = defineProps<{
    video: HTMLVideoElement | undefined;
    frame: ScanFrame | null;
    fullScreen?: boolean;
    statusTarget?: HTMLElement;
  }>();
  const { t } = useI18n();
  const display = shallowRef<ScanFeedback | null>(null);
  const fit = ref("xMidYMid meet");
  const scale = ref(1);
  const geometry = shallowRef({ width: 0, height: 0 });
  let timer: ReturnType<typeof setTimeout> | undefined;

  function clear() {
    clearTimeout(timer);
    display.value = null;
  }

  watch(
    () => props.frame,
    frame => {
      if (!frame) {
        clear();
        return;
      }
      const next = updateScanFeedback(display.value, frame);
      if (next.frame !== display.value?.frame) {
        clearTimeout(timer);
        timer = setTimeout(clear, FEEDBACK_TIMEOUT_MS);
      }
      display.value = next;
    }
  );

  watch(
    () => props.video,
    (video, _, cleanup) => {
      if (!video) return;

      const measure = () => {
        const { videoWidth, videoHeight, clientWidth, clientHeight } = video;
        const cover = getComputedStyle(video).objectFit === "cover";
        fit.value = cover ? "xMidYMid slice" : "xMidYMid meet";
        geometry.value = { width: videoWidth, height: videoHeight };
        if (videoWidth && videoHeight && clientWidth && clientHeight) {
          scale.value = (cover ? Math.max : Math.min)(clientWidth / videoWidth, clientHeight / videoHeight);
        }
      };
      const onVideoResize = () => {
        if (display.value) {
          // Keep the status until another scan arrives, but discard coordinates from the old source size.
          const frame = { ...display.value.frame, width: 0, height: 0 };
          display.value = { ...display.value, frame };
        }
        measure();
      };
      const observer = new ResizeObserver(measure);
      observer.observe(video);
      video.addEventListener("resize", onVideoResize);
      window.addEventListener("resize", measure);
      measure();
      cleanup(() => {
        observer.disconnect();
        video.removeEventListener("resize", onVideoResize);
        window.removeEventListener("resize", measure);
      });
    },
    { flush: "post" }
  );

  const viewBox = computed(() => {
    const frame = display.value?.frame;
    if (
      !frame?.width ||
      !frame.height ||
      frame.width !== geometry.value.width ||
      frame.height !== geometry.value.height
    )
      return null;
    return `0 0 ${frame.width} ${frame.height}`;
  });

  const outlines = computed(() => {
    const current = display.value;
    if (!current) return [];
    const codes = current.status === "read" ? current.frame.barcodes : current.frame.unreadable;
    return codes.flatMap(code => {
      const { x, y, width, height } = code.boundingBox;
      if (!Number.isFinite(x + y + width + height) || (!width && !height)) return [];
      const padding = 3 / scale.value;
      if (hasBarcodeArea(code) && Math.min(width, height) >= padding) {
        return [code.cornerPoints.map(({ x, y }) => `${x},${y}`).join(" ")];
      }
      // A linear code can be thinner than the outline stroke in the preview.
      return [
        `${x - padding},${y - padding} ${x + width + padding},${y - padding} ${x + width + padding},${y + height + padding} ${x - padding},${y + height + padding}`,
      ];
    });
  });

  onBeforeUnmount(clear);
</script>
