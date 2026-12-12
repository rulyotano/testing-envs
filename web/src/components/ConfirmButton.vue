<script setup>
// A button that asks "Sure?" inline before it fires, instead of a browser dialog.
import { ref } from 'vue'

defineProps({ label: { type: String, required: true }, busy: Boolean })
const emit = defineEmits(['confirm'])
const asking = ref(false)

function yes() {
  asking.value = false
  emit('confirm')
}
</script>

<template>
  <span v-if="asking" class="confirm">
    Sure?
    <button class="danger" @click="yes">Yes, {{ label.toLowerCase() }}</button>
    <button @click="asking = false">Cancel</button>
  </span>
  <button v-else class="danger" :disabled="busy" @click="asking = true">{{ label }}</button>
</template>
