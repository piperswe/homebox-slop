<script setup lang="ts">
  import { Button } from "~/components/ui/button";
  import ProfileForm from "~/components/Garage/ProfileForm.vue";
  import type { GarageVehicleDefinitions, VehicleDetail } from "~/lib/api/types/data-contracts";

  const props = defineProps<{ detail: VehicleDetail; serial: string }>();
  const emit = defineEmits<{ saved: [] }>();
  const api = useUserApi();
  const definitions = shallowRef<GarageVehicleDefinitions>();
  const failed = ref(false);
  const busy = ref(false);
  const controller = new AbortController();
  onScopeDispose(() => controller.abort());

  async function setup() {
    busy.value = true;
    const response = await api.garage.definitions(props.detail.groupId, controller.signal).catch(() => null);
    if (controller.signal.aborted) return;
    busy.value = false;
    failed.value = !response || response.error;
    if (response && !response.error) definitions.value = response.data;
  }
</script>

<template>
  <div class="mt-3">
    <ProfileForm
      v-if="definitions"
      :detail="{ ...detail, itemSerial: serial }"
      :definitions="definitions"
      @cancel="definitions = undefined"
      @saved="emit('saved')"
    />
    <Button v-else v-write-guard variant="outline" :disabled="busy" @click="setup">{{
      $t("garage.enable_vehicle")
    }}</Button>
    <p v-if="failed" role="alert">{{ $t("garage.load_error") }}</p>
  </div>
</template>
