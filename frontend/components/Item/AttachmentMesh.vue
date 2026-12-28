<script setup lang="ts">
  import {
    AmbientLight,
    Box3,
    BufferAttribute,
    BufferGeometry,
    DirectionalLight,
    DoubleSide,
    Mesh,
    MeshStandardMaterial,
    PerspectiveCamera,
    Scene,
    Vector3,
    WebGLRenderer,
  } from "three";
  import { OrbitControls } from "three/addons/controls/OrbitControls.js";
  import type { DecodedPreview } from "~/decoders/parsers/types";

  const props = defineProps<{ mesh: NonNullable<DecodedPreview["mesh"]>; title: string }>();
  const host = ref<HTMLElement>();
  const unavailable = ref(false);

  watchEffect(onCleanup => {
    const target = host.value;
    if (!target) return;
    let renderer: WebGLRenderer;
    try {
      renderer = new WebGLRenderer({ alpha: true, antialias: true });
    } catch {
      unavailable.value = true;
      return;
    }
    const scene = new Scene();
    const camera = new PerspectiveCamera(42, 1, 0.01, 200);
    const geometry = new BufferGeometry();
    geometry.setAttribute("position", new BufferAttribute(props.mesh.positions, 3));
    if (props.mesh.indices) geometry.setIndex(new BufferAttribute(props.mesh.indices, 1));
    geometry.computeVertexNormals();
    const material = new MeshStandardMaterial({ color: 0x98aebe, roughness: 0.7, side: DoubleSide });
    const model = new Mesh(geometry, material);
    const box = new Box3().setFromObject(model);
    const width = box.getSize(new Vector3()).length();
    const center = box.getCenter(new Vector3());
    const scale = width > 0 ? 3 / width : 1;
    model.scale.setScalar(scale);
    model.position.copy(center.multiplyScalar(-scale));
    scene.add(model, new AmbientLight(0xffffff, 1.4));
    const light = new DirectionalLight(0xffffff, 3);
    light.position.set(2, 3, 4);
    scene.add(light);
    camera.position.set(3, 2, 4);
    const canvas = renderer.domElement;
    canvas.className = "block size-full";
    canvas.setAttribute("aria-label", props.title);
    canvas.tabIndex = 0;
    target.appendChild(canvas);
    const controls = new OrbitControls(camera, canvas);
    controls.listenToKeyEvents(canvas);
    const draw = () => renderer.render(scene, camera);
    controls.addEventListener("change", draw);
    const resize = new ResizeObserver(() => {
      const { clientWidth: w, clientHeight: h } = target;
      if (!w || !h) return;
      camera.aspect = w / h;
      camera.updateProjectionMatrix();
      renderer.setPixelRatio(Math.min(devicePixelRatio, 2));
      renderer.setSize(w, h, false);
      draw();
    });
    resize.observe(target);
    const lost = () => {
      unavailable.value = true;
    };
    canvas.addEventListener("webglcontextlost", lost);
    onCleanup(() => {
      resize.disconnect();
      canvas.removeEventListener("webglcontextlost", lost);
      controls.dispose();
      geometry.dispose();
      material.dispose();
      renderer.dispose();
      renderer.forceContextLoss();
      canvas.remove();
    });
  });
</script>

<template>
  <p v-if="unavailable" role="status">{{ $t("components.item.attachment_preview.webgl") }}</p>
  <div v-show="!unavailable" ref="host" class="h-[50svh] w-full rounded border"></div>
</template>
