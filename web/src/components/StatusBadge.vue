<script setup>
defineProps({ status: { type: String, required: true } })

const tone = {
  Ready: 'ok',
  Failed: 'bad',
  Unknown: 'muted',
  Deleting: 'muted',
  Pending: 'busy',
  Deploying: 'busy',
  WaitingForImage: 'busy',
}
</script>

<template>
  <span class="badge" :class="tone[status] || 'muted'">{{ status }}</span>
</template>
