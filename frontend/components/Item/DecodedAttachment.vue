<script setup lang="ts">
  import DOMPurify from "dompurify";
  import { Button } from "~/components/ui/button";
  import type { DecodedPreview } from "~/decoders/parsers/types";
  const AttachmentMesh = defineAsyncComponent(() => import("./AttachmentMesh.vue"));

  const props = defineProps<{ result: DecodedPreview; title: string }>();
  const section = ref(0);
  const zoom = ref(1);
  const hiddenLayers = ref(new Set<string>());
  const pixels = ref<HTMLCanvasElement>();
  const activeSection = computed(() => props.result.sections?.[section.value]);
  const layers = computed(() => [
    ...new Set((props.result.paths ?? []).flatMap(path => (path.layer ? [path.layer] : []))),
  ]);
  const viewBox = computed(() => {
    let minX = Infinity,
      minY = Infinity,
      maxX = -Infinity,
      maxY = -Infinity;
    for (const { points } of props.result.paths ?? [])
      for (const [x, y] of points) {
        minX = Math.min(x, minX);
        minY = Math.min(y, minY);
        maxX = Math.max(x, maxX);
        maxY = Math.max(y, maxY);
      }
    if (!Number.isFinite(minX)) return "0 0 1 1";
    const margin = Math.max(0.01, (maxX - minX) * 0.05, (maxY - minY) * 0.05);
    const width = (maxX - minX + 2 * margin) / zoom.value;
    const height = (maxY - minY + 2 * margin) / zoom.value;
    return `${(minX + maxX - width) / 2} ${(minY + maxY - height) / 2} ${width} ${height}`;
  });
  const vectors = computed(() => {
    const reverseY = ["gpx", "kml", "dwg", "dxf", "gerber", "drill"].includes(props.result.format);
    if (!reverseY) return props.result.paths;
    return props.result.paths?.map(path => ({
      ...path,
      points: path.points.map(([x, y]): [number, number] => [x, -y]),
    }));
  });
  const screenBox = computed(() => {
    if (vectors.value === props.result.paths) return viewBox.value;
    const [x, y, w, h] = viewBox.value.split(" ").map(Number);
    return `${x} ${-y! - h!} ${w} ${h}`;
  });

  const srcdoc = computed(() => {
    const html = activeSection.value?.html;
    if (!html) return "";
    const content = DOMPurify.sanitize(html, {
      ALLOWED_TAGS: [
        "p",
        "div",
        "span",
        "section",
        "article",
        "main",
        "header",
        "footer",
        "h1",
        "h2",
        "h3",
        "h4",
        "h5",
        "h6",
        "a",
        "em",
        "strong",
        "b",
        "i",
        "u",
        "s",
        "blockquote",
        "pre",
        "code",
        "hr",
        "br",
        "ol",
        "ul",
        "li",
        "dl",
        "dt",
        "dd",
        "table",
        "thead",
        "tbody",
        "tr",
        "th",
        "td",
        "caption",
        "sup",
        "sub",
        "ruby",
        "rt",
      ],
      ALLOWED_ATTR: ["colspan", "rowspan"],
      ALLOW_DATA_ATTR: false,
      ALLOW_ARIA_ATTR: false,
    });
    return `<!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; base-uri 'none'; form-action 'none'">${content}`;
  });
  watch(
    () => props.result,
    () => {
      section.value = 0;
      zoom.value = 1;
      hiddenLayers.value = new Set();
    }
  );
  watchEffect(() => {
    const image = props.result.image;
    const canvas = pixels.value;
    if (!canvas || !image) return;
    canvas.width = image.width;
    canvas.height = image.height;
    const context = canvas.getContext("2d");
    context?.putImageData(new ImageData(new Uint8ClampedArray(image.rgba), image.width, image.height), 0, 0);
  });

  function toggleLayer(layer: string) {
    const hidden = new Set(hiddenLayers.value);
    if (hidden.has(layer)) hidden.delete(layer);
    else hidden.add(layer);
    hiddenLayers.value = hidden;
  }
</script>

<template>
  <div class="space-y-2">
    <p v-if="result.partial" class="text-sm text-muted-foreground">
      {{ $t("components.item.attachment_preview.partial") }}
    </p>
    <canvas
      v-if="result.image"
      ref="pixels"
      class="mx-auto max-h-[65svh] max-w-full object-contain"
      role="img"
      :aria-label="title"
    />
    <AttachmentMesh v-if="result.mesh" :mesh="result.mesh" :title="title" />
    <div v-if="vectors?.length" class="space-y-2">
      <div class="flex flex-wrap gap-2">
        <Button variant="outline" size="sm" :disabled="zoom >= 8" @click="zoom *= 1.25">{{
          $t("components.item.attachment_preview.zoom_in")
        }}</Button>
        <Button variant="outline" size="sm" :disabled="zoom <= 0.5" @click="zoom /= 1.25">{{
          $t("components.item.attachment_preview.zoom_out")
        }}</Button>
        <Button
          v-for="layer in layers"
          :key="layer"
          variant="outline"
          size="sm"
          :aria-pressed="!hiddenLayers.has(layer)"
          @click="toggleLayer(layer)"
          >{{ layer }}</Button
        >
      </div>
      <svg :viewBox="screenBox" class="h-[50svh] w-full rounded border" role="img" :aria-label="title">
        <template v-for="(shape, index) in vectors" :key="index">
          <text
            v-if="shape.label && (!shape.layer || !hiddenLayers.has(shape.layer))"
            :x="shape.points[0]?.[0]"
            :y="shape.points[0]?.[1]"
            :font-size="Math.min(2, Number(screenBox.split(' ')[2]) / 40)"
            fill="currentColor"
          >
            {{ shape.label }}
          </text>
          <path
            v-else-if="shape.points.length === 1 && (!shape.layer || !hiddenLayers.has(shape.layer))"
            :d="`M${shape.points[0]?.join(' ')} h0`"
            stroke="currentColor"
            stroke-width="6"
            stroke-linecap="round"
            vector-effect="non-scaling-stroke"
          />
          <polyline
            v-else-if="!shape.layer || !hiddenLayers.has(shape.layer)"
            :points="
              [...shape.points, ...(shape.closed ? [shape.points[0]] : [])].map(point => point?.join(',')).join(' ')
            "
            fill="none"
            :stroke="shape.layer ? `hsl(${(layers.indexOf(shape.layer) * 79) % 360} 65% 47%)` : 'currentColor'"
            stroke-width="1.5"
            vector-effect="non-scaling-stroke"
          />
        </template>
      </svg>
    </div>
    <div v-if="result.sections?.length" class="space-y-2">
      <label v-if="result.sections.length > 1" class="flex items-center gap-2 text-sm">
        {{ $t("components.item.attachment_preview.section") }}
        <select v-model.number="section" class="max-w-full rounded border bg-background p-1">
          <option v-for="(entry, index) in result.sections" :key="index" :value="index">
            {{ entry.title }}
          </option>
        </select>
      </label>
      <iframe
        v-if="srcdoc"
        :title="title"
        :srcdoc="srcdoc"
        sandbox=""
        referrerpolicy="no-referrer"
        class="min-h-[40svh] w-full rounded bg-white"
      />
      <pre v-else-if="activeSection?.text" class="whitespace-pre-wrap break-words rounded bg-muted p-3 text-sm">{{
        activeSection.text
      }}</pre>
      <div v-if="activeSection?.rows?.length" class="overflow-auto rounded border">
        <table class="w-full text-left text-sm">
          <thead v-if="activeSection.columns">
            <tr>
              <th v-for="(label, index) in activeSection.columns" :key="index" class="border-b px-2 py-1" scope="col">
                {{ label }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(row, index) in activeSection.rows" :key="index" class="even:bg-muted">
              <td v-for="(column, columnIndex) in row" :key="columnIndex" class="border-b px-2 py-1">
                {{ column }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>
