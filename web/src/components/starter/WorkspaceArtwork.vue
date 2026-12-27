<!-- Decorative layers echo the workspace's split panes. No account or application data. -->
<template>
  <svg class="starter-artwork" viewBox="0 0 480 480" fill="none" aria-hidden="true" focusable="false">
    <defs>
      <linearGradient id="entry-edge">
        <stop stop-color="var(--starter-hover)" />
        <stop offset=".52" stop-color="var(--starter-action)" />
        <stop offset="1" stop-color="var(--starter-hover)" />
      </linearGradient>
      <linearGradient id="entry-face" x2="1" y2=".8">
        <stop stop-color="var(--starter-glow)" />
        <stop offset=".55" stop-color="var(--starter-action)" />
        <stop offset="1" stop-color="var(--starter-hover)" />
      </linearGradient>
      <linearGradient id="entry-glass" x2=".8" y2="1">
        <stop stop-color="white" stop-opacity=".96" />
        <stop offset=".6" stop-color="var(--starter-glow)" stop-opacity=".6" />
        <stop offset="1" stop-color="white" stop-opacity=".9" />
      </linearGradient>
      <radialGradient id="entry-orb" cx=".28" cy=".22" r=".8">
        <stop stop-color="white" />
        <stop offset=".32" stop-color="var(--starter-glow)" />
        <stop offset="1" stop-color="var(--starter-action)" />
      </radialGradient>
      <radialGradient id="entry-shadow">
        <stop stop-color="var(--starter-hover)" stop-opacity=".36" />
        <stop offset="1" stop-color="var(--starter-action)" stop-opacity="0" />
      </radialGradient>
      <path id="entry-layer" d="M-137 -11 -23 -77Q0 -90 23 -77L137 -11Q156 0 137 11L23 77Q0 90 -23 77L-137 11Q-156 0 -137 -11Z" />
      <path id="entry-side" d="M-146 0Q-146 6 -137 11L-23 77Q0 90 23 77L137 11Q146 6 146 0V14Q146 20 137 25L23 91Q0 104 -23 91L-137 25Q-146 20 -146 14Z" />
      <path id="entry-tile" d="M-53 -5 -9 -30Q0 -35 9 -30L53 -5Q61 0 53 5L9 30Q0 35 -9 30L-53 5Q-61 0 -53 -5Z" />
    </defs>
    <g transform="translate(240 236)">
      <ellipse cy="135" rx="194" ry="69" fill="url(#entry-shadow)" />
      <g stroke="currentColor" stroke-opacity=".22">
        <ellipse cy="98" rx="198" ry="101" />
        <ellipse cy="98" rx="230" ry="122" stroke-dasharray="3 6" />
        <path d="M-146 82V-90M146 82V-90M0 -143V-209" stroke-dasharray="3 5" />
      </g>
      <g transform="translate(0 64)">
        <use href="#entry-side" fill="url(#entry-edge)" />
        <use href="#entry-layer" fill="url(#entry-face)" stroke="white" stroke-opacity=".6" />
      </g>
      <use href="#entry-side" fill="url(#entry-glass)" stroke="white" />
      <use href="#entry-layer" fill="url(#entry-glass)" stroke="white" stroke-width="2" />
      <g transform="translate(0 -66)">
        <use href="#entry-side" fill="url(#entry-edge)" />
        <use href="#entry-layer" fill="url(#entry-face)" stroke="white" stroke-opacity=".7" />
        <g fill="url(#entry-glass)" stroke="white" stroke-opacity=".7">
          <use href="#entry-tile" y="-39" />
          <use href="#entry-tile" x="-67" />
          <use href="#entry-tile" y="39" />
        </g>
        <use href="#entry-tile" x="67" fill="var(--starter-hover)" fill-opacity=".5" />
        <use href="#entry-tile" x="67" y="-22" fill="url(#entry-glass)" />
        <use href="#entry-tile" x="67" y="-30" fill="white" />
      </g>
      <g fill="url(#entry-orb)">
        <circle cx="-132" cy="-131" r="17" />
        <circle cx="176" cy="45" r="24" />
        <circle cx="-161" cy="157" r="9" />
        <circle cx="105" cy="-158" r="6" />
      </g>
      <path fill="currentColor" d="M-184 -46Q-183 -29 -168 -28Q-183 -27 -184 -10Q-185 -27 -200 -28Q-185 -29 -184 -46M152 -154Q153 -133 173 -132Q153 -131 152 -110Q151 -131 131 -132Q151 -133 152 -154" />
    </g>
  </svg>
</template>
<style scoped>
.starter-artwork { display: block; inline-size: 100%; max-inline-size: 32rem; color: var(--starter-accent); pointer-events: none; }
@media (forced-colors: active) { .starter-artwork { display: none; } }
</style>
