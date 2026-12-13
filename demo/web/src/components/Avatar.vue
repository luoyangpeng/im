<template>
  <div class="im-avatar" :class="[size, { round }]" :style="{ background: color }">
    <img v-if="src" :src="src" alt="" />
    <template v-else>{{ letter }}</template>
  </div>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { avatarColor, initialOf } from "@/utils/format";

const props = withDefaults(
  defineProps<{
    name?: string;
    src?: string;
    size?: "sm" | "" | "lg";
    round?: boolean;
  }>(),
  { name: "", src: "", size: "", round: false }
);

const letter = computed(() => initialOf(props.name));
const color = computed(() => avatarColor(props.name));
</script>
