<script setup lang="ts">
  import { onMounted, onBeforeUnmount, watch, nextTick } from "vue";
  import { ActiveSelection, Canvas, IText, Textbox, Rect, Line, Group, FabricImage, FabricObject } from "fabric";
  import type { AlignTarget } from "./ToolRail.vue";
  import LabelTemplateEditorRuler from "./Ruler.vue";
  import { RULER_SIZE, type RulerUnit } from "./ruler-ticks";
  import { MM_TO_PX, type LabelBorder } from "./label-border";
  import {
    applyTextFrame,
    installTextFrameSupport,
    naturalTextHeight,
    type FrameTextbox,
    type TextBoxData,
  } from "./text-frame";

  // Fabric 7 anchors new objects at their centre by default. The server
  // renderer and the transform panel work in top-left coordinates, so keep
  // every object created in the editor on a left/top origin.
  FabricObject.ownDefaults.originX = "left";
  FabricObject.ownDefaults.originY = "top";

  installTextFrameSupport();

  const props = defineProps<{
    width: number;
    height: number;
    dpi: number;
    canvasData?: Record<string, unknown>;
    snapToGrid?: boolean;
    gridSize?: number;
    showGrid?: boolean;
    labelBorder?: LabelBorder;
    showRuler?: boolean;
    rulerUnit?: RulerUnit;
  }>();

  const emit = defineEmits<{
    "update:canvasData": [data: Record<string, unknown>];
    selectionChanged: [object: FabricObject | null];
    loaded: [];
    loadError: [];
  }>();

  const canvasRef = ref<HTMLCanvasElement | null>(null);
  const gridCanvasRef = ref<HTMLCanvasElement | null>(null);
  const canvasContainerRef = ref<HTMLDivElement | null>(null);
  let fabricCanvas: Canvas | null = null;
  const canvasLifetime = new AbortController();
  const isLoadingData = ref(false); // Prevent editing and saving during load
  const selectionCount = ref(0);

  // Zoom controls
  const zoomLevel = ref(1);
  const MIN_ZOOM = 0.25;
  const MAX_ZOOM = 4;
  const ZOOM_STEP = 0.25;

  function setZoom(level: number) {
    zoomLevel.value = Math.max(MIN_ZOOM, Math.min(MAX_ZOOM, level));
    if (fabricCanvas) {
      fabricCanvas.setZoom(zoomLevel.value);
      fabricCanvas.setDimensions({
        width: displayWidth.value * zoomLevel.value,
        height: displayHeight.value * zoomLevel.value,
      });
      fabricCanvas.renderAll();
    }
    drawGrid();
  }

  function zoomIn() {
    setZoom(zoomLevel.value + ZOOM_STEP);
  }

  function zoomOut() {
    setZoom(zoomLevel.value - ZOOM_STEP);
  }

  function zoomToFit() {
    if (!canvasContainerRef.value) {
      setZoom(1);
      return;
    }

    // Padding, plus the rulers when they are shown
    const chrome = 40 + (props.showRuler ? RULER_SIZE : 0);
    const containerWidth = canvasContainerRef.value.clientWidth - chrome;
    const containerHeight = Math.max(canvasContainerRef.value.clientHeight - chrome, 200);

    const scaleX = containerWidth / displayWidth.value;
    const scaleY = containerHeight / displayHeight.value;
    const scale = Math.min(scaleX, scaleY, MAX_ZOOM);

    setZoom(Math.max(MIN_ZOOM, scale));
  }

  function zoomTo100() {
    setZoom(1);
  }

  // Default grid size in pixels (10 pixels = approx 2.6mm at 96 DPI). The
  // value is typed by the user; a zero or negative step would never end the
  // grid loops, so keep it at the input's minimum.
  const effectiveGridSize = computed(() => Math.max(5, Number(props.gridSize) || 10));

  // Convert mm to pixels for display (at 96 DPI for screen)
  const screenDPI = 96;
  const displayWidth = computed(() => Math.round((props.width / 25.4) * screenDPI));
  const displayHeight = computed(() => Math.round((props.height / 25.4) * screenDPI));

  // ---------------------------------------------------------------------------
  // History (undo / redo). Each entry is the serialized canvas; the current
  // state is history[historyIndex].
  // ---------------------------------------------------------------------------
  const history = ref<string[]>([]);
  const historyIndex = ref(-1);
  const MAX_HISTORY = 50;
  let isRestoringHistory = false;

  const canUndo = computed(() => !isLoadingData.value && historyIndex.value > 0);
  const canRedo = computed(
    () => !isLoadingData.value && historyIndex.value >= 0 && historyIndex.value < history.value.length - 1
  );

  function pushHistory(json: Record<string, unknown>) {
    if (isRestoringHistory) return;
    const serialized = JSON.stringify(json);
    if (history.value[historyIndex.value] === serialized) return;
    const next = history.value.slice(0, historyIndex.value + 1);
    next.push(serialized);
    if (next.length > MAX_HISTORY) next.shift();
    history.value = next;
    historyIndex.value = next.length - 1;
  }

  async function restoreHistory(index: number) {
    const canvas = fabricCanvas;
    if (!canvas || isLoadingData.value) return;
    const serialized = history.value[index];
    if (!serialized) return;
    isRestoringHistory = true;
    isLoadingData.value = true;
    try {
      const data = JSON.parse(serialized) as Record<string, unknown>;
      await canvas.loadFromJSON(data, undefined, { signal: canvasLifetime.signal });
      if (fabricCanvas !== canvas) return;
      prepareLoadedObjects();
      canvas.discardActiveObject();
      recoverOffCanvasObjects();
      historyIndex.value = index;
      emit("update:canvasData", data);
      emit("selectionChanged", null);
    } finally {
      if (fabricCanvas === canvas) {
        isLoadingData.value = false;
        isRestoringHistory = false;
        nextTick(() => drawGrid());
      }
    }
  }

  function undo() {
    if (canUndo.value) restoreHistory(historyIndex.value - 1);
  }

  function redo() {
    if (canRedo.value) restoreHistory(historyIndex.value + 1);
  }

  function initCanvas() {
    if (!canvasRef.value) return;

    fabricCanvas = new Canvas(canvasRef.value, {
      width: displayWidth.value,
      height: displayHeight.value,
      backgroundColor: "transparent", // Grid canvas provides the white background
      selection: true,
      preserveObjectStacking: true,
    });

    // The editor mounts only after its template has arrived. An empty object
    // is a valid initial design, not a signal to wait for the first edit.
    const canvas = fabricCanvas;
    if (props.canvasData && Object.keys(props.canvasData).length > 0) {
      isLoadingData.value = true;
      void canvas
        .loadFromJSON(props.canvasData, undefined, { signal: canvasLifetime.signal })
        .then(() => {
          if (fabricCanvas !== canvas) return;
          prepareLoadedObjects();
          canvas.renderAll();
          isLoadingData.value = false;
          recoverOffCanvasObjects();
          onInitialLoad();
        })
        .catch(error => {
          if (fabricCanvas !== canvas) return;
          // Never replace the saved design with a partially loaded/blank
          // canvas if an embedded object cannot be restored.
          console.error("Failed to load label canvas", error);
          emit("loadError");
        });
    } else {
      onInitialLoad();
    }

    fabricCanvas.on("object:modified", e => {
      if (e.target) {
        if (e.target instanceof Textbox) applyAutofit(e.target as FrameTextbox);
        clampToCanvas(e.target);
      }
      saveCanvas();
      selectionChanged();
    });
    fabricCanvas.on("object:added", () => {
      saveCanvas();
      nextTick(() => drawGrid());
    });
    fabricCanvas.on("object:removed", () => {
      saveCanvas();
      nextTick(() => drawGrid());
    });

    fabricCanvas.on("selection:created", selectionChanged);
    fabricCanvas.on("selection:updated", selectionChanged);
    fabricCanvas.on("selection:cleared", selectionChanged);

    // Snap to grid on object moving, then keep the object on the label
    fabricCanvas.on("object:moving", e => {
      if (!e.target) return;

      const obj = e.target;
      if (props.snapToGrid) {
        const gridSize = effectiveGridSize.value;
        obj.set({
          left: Math.round((obj.left || 0) / gridSize) * gridSize,
          top: Math.round((obj.top || 0) / gridSize) * gridSize,
        });
      }

      clampToCanvas(obj);
    });

    // Handle textbox scaling - capture the final dimensions and reset scale
    fabricCanvas.on("object:scaling", e => {
      const obj = e.target as FrameTextbox;
      if (!(obj instanceof Textbox)) return;

      const newWidth = Math.round((obj.width || 150) * (obj.scaleX || 1));
      const newHeight = Math.round((obj.height || 50) * (obj.scaleY || 1));

      // Data first: a frame reads its height back when the width change re-measures the box.
      obj.data = {
        ...obj.data,
        fixedWidth: newWidth,
        fixedHeight: newHeight,
      };
      obj.set({
        width: newWidth,
        scaleX: 1,
        scaleY: 1,
      });
      obj.initDimensions();

      if (obj.data?.autofit) {
        applyAutofit(obj);
      }
    });

    fabricCanvas.on("text:changed", e => {
      if (!fabricCanvas) return;
      if (e.target instanceof Textbox) applyAutofit(e.target as FrameTextbox);
      fabricCanvas.requestRenderAll();
      saveCanvas(false);
      selectionChanged();
    });
  }

  function selectionChanged() {
    const selected = fabricCanvas?.getActiveObjects() ?? [];
    selectionCount.value = selected.length;
    emit("selectionChanged", selected.length === 1 ? selected[0]! : null);
  }

  // Move an object so its bounding box stays on the label. Objects larger than
  // the label are pinned to the top/left edge so they remain reachable.
  // Returns true if the object was moved.
  function clampToCanvas(obj: FabricObject): boolean {
    obj.setCoords();
    const bounds = obj.getBoundingRect();
    const maxW = displayWidth.value;
    const maxH = displayHeight.value;

    let dx = 0;
    if (bounds.left < 0 || bounds.width >= maxW) {
      dx = -bounds.left;
    } else if (bounds.left + bounds.width > maxW) {
      dx = maxW - (bounds.left + bounds.width);
    }

    let dy = 0;
    if (bounds.top < 0 || bounds.height >= maxH) {
      dy = -bounds.top;
    } else if (bounds.top + bounds.height > maxH) {
      dy = maxH - (bounds.top + bounds.height);
    }

    if (dx === 0 && dy === 0) return false;

    obj.set({ left: (obj.left || 0) + dx, top: (obj.top || 0) + dy });
    obj.setCoords();
    return true;
  }

  // Bring back objects saved outside the label (e.g. dragged off before
  // clamping existed) so they can be selected and edited again. Only the view
  // changes: the stored design stays as it is until something is edited.
  function recoverOffCanvasObjects() {
    if (!fabricCanvas) return;
    fabricCanvas.getObjects().forEach(clampToCanvas);
    fabricCanvas.renderAll();
  }

  // Text frames need their handles and measurements set up after every load.
  function prepareLoadedObjects() {
    if (!fabricCanvas) return;
    for (const obj of fabricCanvas.getObjects()) {
      if (obj instanceof Textbox) applyTextFrame(obj as FrameTextbox);
    }
  }

  // Measure in the local text frame, before the object's canvas transform.
  function applyAutofit(textObj: FrameTextbox) {
    if (!textObj.data?.autofit) return;
    const maxWidth = textObj.data.fixedWidth || textObj.width;
    const maxHeight = textObj.data.fixedHeight ?? 0;
    const maxFontSize = Math.max(1, Math.min(2048, textObj.data.maxFontSize || textObj.fontSize || 16));
    if (maxWidth <= 0 || maxHeight <= 0) {
      textObj.set("fontSize", maxFontSize);
      return;
    }

    const minFontSize = Math.min(6, maxFontSize);
    let best = minFontSize;
    let low = minFontSize;
    let high = Math.floor(maxFontSize);
    while (low <= high) {
      const size = Math.floor((low + high) / 2);
      textObj.set("fontSize", size);
      if (textObj.calcTextWidth() <= maxWidth && naturalTextHeight(textObj) <= maxHeight) {
        best = size;
        low = size + 1;
      } else {
        high = size - 1;
      }
    }
    textObj.set("fontSize", best);
  }

  // Draw grid on the grid canvas (also serves as background)
  function drawGrid() {
    if (!gridCanvasRef.value) return;

    const ctx = gridCanvasRef.value.getContext("2d");
    if (!ctx) return;

    const zoom = zoomLevel.value;
    const width = displayWidth.value * zoom;
    const height = displayHeight.value * zoom;
    const gridSize = effectiveGridSize.value * zoom;

    gridCanvasRef.value.width = width;
    gridCanvasRef.value.height = height;

    ctx.fillStyle = "#ffffff";
    ctx.fillRect(0, 0, width, height);

    if (props.showGrid) {
      ctx.strokeStyle = "#e0e0e0";
      ctx.lineWidth = 0.5;

      for (let x = 0; x <= width; x += gridSize) {
        ctx.beginPath();
        ctx.moveTo(x, 0);
        ctx.lineTo(x, height);
        ctx.stroke();
      }

      for (let y = 0; y <= height; y += gridSize) {
        ctx.beginPath();
        ctx.moveTo(0, y);
        ctx.lineTo(width, y);
        ctx.stroke();
      }
    }

    drawLabelBorder(ctx, width, height, zoom);
  }

  // The label border is not a canvas object: it is painted on the background
  // layer exactly where the server renderer draws it, behind every element.
  function drawLabelBorder(ctx: CanvasRenderingContext2D, width: number, height: number, zoom: number) {
    const border = props.labelBorder;
    if (!border?.enabled) return;
    const lineWidth = Math.min(width, height, Math.max(0.5, border.width * MM_TO_PX * zoom));
    const maxInset = Math.max(0, (Math.min(width, height) - lineWidth) / 2);
    const inset = Math.min(Math.max(0, border.inset * MM_TO_PX * zoom), maxInset);
    const w = width - inset * 2 - lineWidth;
    const h = height - inset * 2 - lineWidth;
    if (w < 0 || h < 0) return;
    ctx.strokeStyle = border.color || "#000000";
    ctx.lineWidth = lineWidth;
    ctx.strokeRect(inset + lineWidth / 2, inset + lineWidth / 2, w, h);
  }

  let batchingRemoval = false;
  function saveCanvas(recordHistory = true) {
    if (!fabricCanvas || isLoadingData.value || batchingRemoval) return;
    const json = fabricCanvas.toObject(["data"]) as Record<string, unknown>;
    if (recordHistory) pushHistory(json);
    emit("update:canvasData", json);
  }

  function addText(text: string = "Text", options: Record<string, unknown> = {}) {
    if (!fabricCanvas || isLoadingData.value) return;

    const defaultWidth = 150;

    // New text is a wrapping frame whose height follows the text until the
    // user drags the bottom handle or types a height.
    const textObj = new Textbox(text, {
      left: 20,
      top: 20,
      width: defaultWidth,
      fontSize: 16,
      fontFamily: "Arial",
      fill: "#000000",
      textAlign: "left",
      splitByGrapheme: false,
      data: {
        autofit: false,
        wrap: true,
        maxFontSize: 16,
        fixedWidth: defaultWidth,
        fixedHeight: null,
      },
      ...options,
    } as ConstructorParameters<typeof Textbox>[1] & { data: TextBoxData });
    applyTextFrame(textObj as FrameTextbox);

    fabricCanvas.add(textObj);
    fabricCanvas.setActiveObject(textObj);
    fabricCanvas.renderAll();
    saveCanvas();
  }

  function addBarcode(format: string, contentSource: string) {
    if (!fabricCanvas || isLoadingData.value) return;

    const rect = new Rect({
      left: 0,
      top: 0,
      width: 100,
      height: 100,
      fill: "#f0f0f0",
      stroke: "#cccccc",
      strokeWidth: 1,
    });

    const label = new IText(`[${format.toUpperCase()}]`, {
      left: 5,
      top: 40,
      fontSize: 12,
      fontFamily: "Arial",
      fill: "#666666",
      selectable: false,
      evented: false,
    });

    const group = new Group([rect, label], {
      left: 20,
      top: 20,
      data: {
        type: "barcode",
        format,
        contentSource,
      },
    } as ConstructorParameters<typeof Group>[1] & {
      data: Record<string, unknown>;
    });

    const bounds = group.getBoundingRect();
    const fit = Math.min(1, displayWidth.value / bounds.width, displayHeight.value / bounds.height);
    group.scale(fit);
    clampToCanvas(group);
    fabricCanvas.add(group);
    fabricCanvas.setActiveObject(group);
    fabricCanvas.renderAll();
    saveCanvas();
  }

  function addShape(shapeType: "rect" | "line") {
    if (!fabricCanvas || isLoadingData.value) return;

    let shape: FabricObject;

    if (shapeType === "rect") {
      // A new rectangle frames the label with a 1 mm inset, so a border is one
      // click; it can still be dragged smaller.
      const inset = Math.round(MM_TO_PX);
      shape = new Rect({
        left: inset,
        top: inset,
        width: Math.max(10, displayWidth.value - inset * 2),
        height: Math.max(10, displayHeight.value - inset * 2),
        fill: "transparent",
        stroke: "#000000",
        strokeWidth: 1,
      });
    } else {
      shape = new Line([0, 0, 100, 0], {
        left: 20,
        top: 20,
        stroke: "#000000",
        strokeWidth: 1,
      });
    }

    clampToCanvas(shape);
    fabricCanvas.add(shape);
    fabricCanvas.setActiveObject(shape);
    fabricCanvas.renderAll();
    saveCanvas();
  }

  // Embed a raster image. The data URL travels inside the template JSON and is
  // decoded by the server renderer, so there is nothing to upload separately.
  async function addImage(file: File) {
    const canvas = fabricCanvas;
    if (!canvas || isLoadingData.value) return;

    const dataUrl = await new Promise<string>((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(String(reader.result));
      reader.onerror = () => reject(reader.error);
      reader.readAsDataURL(file);
    });

    const img = await FabricImage.fromURL(dataUrl);
    if (fabricCanvas !== canvas || isLoadingData.value) {
      img.dispose();
      return;
    }
    // Fit into 40% of the label, keeping aspect ratio
    const maxW = displayWidth.value * 0.4;
    const maxH = displayHeight.value * 0.8;
    const scale = Math.min(maxW / (img.width || 1), maxH / (img.height || 1), 1);
    img.set({ left: 20, top: 20, scaleX: scale, scaleY: scale });

    canvas.add(img);
    canvas.setActiveObject(img);
    canvas.renderAll();
    saveCanvas();
  }

  function deleteSelected() {
    if (!fabricCanvas || isLoadingData.value) return;

    const active = fabricCanvas.getActiveObjects();
    if (active.length === 0) return;
    fabricCanvas.discardActiveObject();
    batchingRemoval = true;
    try {
      fabricCanvas.remove(...active);
    } finally {
      batchingRemoval = false;
    }
    fabricCanvas.renderAll();
    saveCanvas();
  }

  interface Bounds {
    left: number;
    top: number;
    width: number;
    height: number;
  }

  // Move obj so that its bounding box sits against the given edge or centre
  // line of bounds. Works for rotated objects because it goes through the
  // bounding rect rather than left/top directly.
  function alignObjectTo(obj: FabricObject, target: AlignTarget, bounds: Bounds) {
    const rect = obj.getBoundingRect();
    const dx = (obj.left || 0) - rect.left;
    const dy = (obj.top || 0) - rect.top;

    switch (target) {
      case "left":
        obj.set({ left: bounds.left + dx });
        break;
      case "center":
        obj.set({ left: bounds.left + (bounds.width - rect.width) / 2 + dx });
        break;
      case "right":
        obj.set({ left: bounds.left + bounds.width - rect.width + dx });
        break;
      case "top":
        obj.set({ top: bounds.top + dy });
        break;
      case "middle":
        obj.set({ top: bounds.top + (bounds.height - rect.height) / 2 + dy });
        break;
      case "bottom":
        obj.set({ top: bounds.top + bounds.height - rect.height + dy });
        break;
    }
    obj.setCoords();
  }

  // Align the selected object (or a whole multi-selection) against the label edges / center.
  function alignSelected(target: AlignTarget) {
    if (!fabricCanvas || isLoadingData.value) return;
    const obj = fabricCanvas.getActiveObject();
    if (!obj) return;

    alignObjectTo(obj, target, {
      left: 0,
      top: 0,
      width: displayWidth.value,
      height: displayHeight.value,
    });
    clampToCanvas(obj);
    fabricCanvas.renderAll();
    saveCanvas();
    selectionChanged();
  }

  // Align every object of a multi-selection against the selection's own bounds,
  // e.g. left edges flush or centred on a common line.
  function alignWithinSelection(target: AlignTarget) {
    if (!fabricCanvas || isLoadingData.value) return;
    const active = fabricCanvas.getActiveObject();
    if (!(active instanceof ActiveSelection)) return;
    const objects = active.getObjects();
    if (objects.length < 2) return;

    const bounds = active.getBoundingRect();
    // Objects inside a selection carry selection-relative coordinates; leave the
    // selection so each one can be moved in label coordinates, then reselect.
    fabricCanvas.discardActiveObject();
    for (const obj of objects) {
      alignObjectTo(obj, target, bounds);
      clampToCanvas(obj);
    }
    const reselected = new ActiveSelection(objects, { canvas: fabricCanvas });
    fabricCanvas.setActiveObject(reselected);
    fabricCanvas.requestRenderAll();
    saveCanvas();
    selectionChanged();
  }

  function nudgeSelected(dx: number, dy: number) {
    if (!fabricCanvas || isLoadingData.value) return;
    const obj = fabricCanvas.getActiveObject();
    if (!obj) return;
    obj.set({ left: (obj.left || 0) + dx, top: (obj.top || 0) + dy });
    clampToCanvas(obj);
    fabricCanvas.renderAll();
    saveCanvas();
    selectionChanged();
  }

  function updateSelectedObject(updates: Record<string, unknown>) {
    if (!fabricCanvas || isLoadingData.value) return;

    const [activeObject, ...others] = fabricCanvas.getActiveObjects();
    if (activeObject && !others.length) {
      if ("data" in updates) {
        (activeObject as FabricObject & { data?: Record<string, unknown> }).data = updates.data as Record<
          string,
          unknown
        >;
        const { data: _, ...restUpdates } = updates;
        if (Object.keys(restUpdates).length > 0) {
          activeObject.set(restUpdates as Partial<FabricObject>);
        }
      } else {
        activeObject.set(updates as Partial<FabricObject>);
      }
      if (activeObject instanceof Textbox) {
        applyTextFrame(activeObject as FrameTextbox);
        applyAutofit(activeObject as FrameTextbox);
      }
      clampToCanvas(activeObject);
      fabricCanvas.renderAll();
      saveCanvas();
      selectionChanged();
    }
  }

  function insertField(field: string) {
    const active = fabricCanvas?.getActiveObject();
    if (!(active instanceof Textbox) || isLoadingData.value) return;
    const placeholder = `{{${field}}}`;
    const start = active.isEditing ? active.selectionStart : active.graphemeSplit(active.text).length;
    const end = active.isEditing ? active.selectionEnd : start;
    active.insertChars(placeholder, undefined, start, end);
    if (active.isEditing && active.hiddenTextarea) {
      const cursor = start + active.graphemeSplit(placeholder).length;
      active.hiddenTextarea.value = active.text;
      active.setSelectionStart(cursor);
      active.setSelectionEnd(cursor);
      active.hiddenTextarea.focus();
      applyAutofit(active as FrameTextbox);
      fabricCanvas?.requestRenderAll();
      saveCanvas(false);
      selectionChanged();
    } else {
      updateSelectedObject({});
    }
  }

  function commitTextEditing() {
    const active = fabricCanvas?.getActiveObject();
    if (active instanceof Textbox && active.isEditing) active.exitEditing();
  }

  function getCanvas() {
    return fabricCanvas;
  }

  // Layer management methods
  interface LayerItem {
    index: number;
    type: string;
    name: string;
    visible: boolean;
    object: FabricObject;
  }

  function getLayers(): LayerItem[] {
    if (!fabricCanvas) return [];

    const objects = fabricCanvas.getObjects();
    return objects
      .map((obj, index) => ({
        index,
        type: obj.type || "object",
        name: (obj as FabricObject & { text?: string }).text || obj.type || "Object",
        visible: obj.visible !== false,
        object: obj,
      }))
      .reverse();
  }

  function selectLayerByIndex(index: number) {
    if (!fabricCanvas) return;

    const obj = fabricCanvas.getObjects()[index];
    if (obj) {
      fabricCanvas.setActiveObject(obj);
      fabricCanvas.renderAll();
      emit("selectionChanged", obj);
    }
  }

  function bringForward(index: number) {
    if (!fabricCanvas || isLoadingData.value) return;
    const objects = fabricCanvas.getObjects();
    const obj = objects[index];
    if (obj && index < objects.length - 1) {
      fabricCanvas.bringObjectForward(obj);
      fabricCanvas.renderAll();
      saveCanvas();
    }
  }

  function sendBackward(index: number) {
    if (!fabricCanvas || isLoadingData.value) return;
    const obj = fabricCanvas.getObjects()[index];
    if (obj && index > 0) {
      fabricCanvas.sendObjectBackwards(obj);
      fabricCanvas.renderAll();
      saveCanvas();
    }
  }

  function bringToFront(index: number) {
    if (!fabricCanvas || isLoadingData.value) return;
    const objects = fabricCanvas.getObjects();
    const obj = objects[index];
    if (obj && index < objects.length - 1) {
      fabricCanvas.bringObjectToFront(obj);
      fabricCanvas.renderAll();
      saveCanvas();
    }
  }

  function sendToBack(index: number) {
    if (!fabricCanvas || isLoadingData.value) return;
    const obj = fabricCanvas.getObjects()[index];
    if (obj && index > 0) {
      fabricCanvas.sendObjectToBack(obj);
      fabricCanvas.renderAll();
      saveCanvas();
    }
  }

  function toggleLayerVisibility(index: number) {
    if (!fabricCanvas || isLoadingData.value) return;
    const obj = fabricCanvas.getObjects()[index];
    if (obj) {
      obj.visible = !obj.visible;
      fabricCanvas.renderAll();
      saveCanvas();
    }
  }

  defineExpose({
    addText,
    addBarcode,
    addShape,
    addImage,
    deleteSelected,
    alignSelected,
    alignWithinSelection,
    selectionCount,
    updateSelectedObject,
    insertField,
    commitTextEditing,
    getCanvas,
    getLayers,
    selectLayerByIndex,
    bringForward,
    sendBackward,
    bringToFront,
    sendToBack,
    toggleLayerVisibility,
    undo,
    redo,
    canUndo,
    canRedo,
    zoomIn,
    zoomOut,
    zoomToFit,
    zoomTo100,
    zoomLevel,
    displayWidth,
    displayHeight,
  });

  // Clicking the Fabric surface gives the editor a keyboard focus target
  // without stealing focus from the toolbar, inspector, or open menus.
  function focusCanvas(e: PointerEvent) {
    if (e.target instanceof HTMLCanvasElement) {
      canvasContainerRef.value?.focus({ preventScroll: true });
    }
  }

  function handleKeyDown(e: KeyboardEvent) {
    if (!fabricCanvas || isLoadingData.value || e.defaultPrevented) return;
    // Only the canvas focus target owns editing shortcuts. Keys on an
    // interactive control or another page/dialog keep their normal meaning.
    if (e.target !== canvasContainerRef.value && !(e.target instanceof HTMLCanvasElement)) return;

    const activeObject = fabricCanvas.getActiveObject();
    if (activeObject && (activeObject as { isEditing?: boolean }).isEditing) {
      return;
    }

    const mod = e.metaKey || e.ctrlKey;
    if (mod && e.key.toLowerCase() === "z") {
      e.preventDefault();
      if (e.shiftKey) redo();
      else undo();
      return;
    }
    if (mod && e.key.toLowerCase() === "y") {
      e.preventDefault();
      redo();
      return;
    }

    if (e.key === "Delete" || e.key === "Backspace") {
      e.preventDefault();
      deleteSelected();
      return;
    }

    const step = e.shiftKey ? 10 : 1;
    switch (e.key) {
      case "ArrowLeft":
        e.preventDefault();
        nudgeSelected(-step, 0);
        break;
      case "ArrowRight":
        e.preventDefault();
        nudgeSelected(step, 0);
        break;
      case "ArrowUp":
        e.preventDefault();
        nudgeSelected(0, -step);
        break;
      case "ArrowDown":
        e.preventDefault();
        nudgeSelected(0, step);
        break;
    }
  }

  onMounted(() => {
    nextTick(() => {
      initCanvas();
      drawGrid();
    });
  });

  onBeforeUnmount(() => {
    canvasLifetime.abort();
    const canvas = fabricCanvas;
    fabricCanvas = null;
    if (canvas) void canvas.dispose();
  });

  // Watch for dimension changes
  watch([displayWidth, displayHeight], () => {
    if (fabricCanvas) {
      fabricCanvas.setZoom(zoomLevel.value);
      fabricCanvas.setDimensions({
        width: displayWidth.value * zoomLevel.value,
        height: displayHeight.value * zoomLevel.value,
      });
      fabricCanvas.renderAll();
    }
    drawGrid();
  });

  // Watch for grid and border settings changes
  watch(
    () => [props.showGrid, props.gridSize, props.labelBorder],
    () => {
      drawGrid();
    },
    { deep: true }
  );

  // After the template's objects are on the canvas: seed the history, fit the
  // label into the viewport (a 62x29mm label is only ~234px wide at 100%) and
  // let the parent refresh its layer list.
  function onInitialLoad() {
    if (fabricCanvas) {
      // The design as it is stored, not as it is shown: taking back every edit leads to it.
      history.value = [JSON.stringify(props.canvasData ?? {})];
      historyIndex.value = 0;
    }
    nextTick(() => {
      if (!fabricCanvas) return;
      zoomToFit();
      emit("loaded");
    });
  }
</script>

<template>
  <div
    ref="canvasContainerRef"
    tabindex="0"
    class="min-h-[300px] overflow-auto rounded border bg-gray-100 p-4 dark:bg-zinc-800"
    @pointerdown.capture="focusCanvas"
    @keydown="handleKeyDown"
  >
    <!-- Rulers wrap the label itself so 0,0 lines up with its top-left corner and they scroll with it -->
    <LabelTemplateEditorRuler
      :visible="!!showRuler"
      :width="props.width"
      :height="props.height"
      :pixel-width="displayWidth * zoomLevel"
      :pixel-height="displayHeight * zoomLevel"
      :unit="rulerUnit"
    >
      <div class="relative inline-block align-top shadow-lg">
        <!--
          Grid layer (behind fabric canvas). drawGrid sizes it; binding width/height
          here as well would let Vue reset the element, and with it the drawing,
          on the render that follows every zoom change.
        -->
        <canvas ref="gridCanvasRef" class="pointer-events-none absolute left-0 top-0" :style="{ zIndex: 0 }" />
        <!-- Fabric canvas (front, with transparent background area) -->
        <canvas ref="canvasRef" class="relative" :style="{ zIndex: 1 }" />
      </div>
    </LabelTemplateEditorRuler>
  </div>
</template>
