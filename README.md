# opendeck-audio — Dynamic Audio Mixer for OpenDeck (Linux)

Plugin nativo en **Go** (sin dependencias externas) para [OpenDeck](https://github.com/nekename/OpenDeck) que convierte tu **Stream Deck XL** (u otro controlador compatible con OpenAction) en una mezcladora de audio dinámica por aplicación en **Arch Linux** (PipeWire / `pipewire-pulse` / PulseAudio).

A diferencia de los plugins estáticos donde tienes que mapear manualmente cada aplicación, **Dynamic Audio Mixer** detecta en tiempo real los flujos de audio mediante `pactl subscribe`:

- Cuando una aplicación **empieza a reproducir audio**, aparece automáticamente en un slot libre con su icono del sistema, nombre, color identificador, porcentaje y barra de volumen.
- Cuando una aplicación **deja de reproducir audio** (se pausa/corked o se cierra), desaparece automáticamente tras un pequeño periodo de gracia configurable (por defecto `3s`) y los botones vuelven a apagarse o se compactan.

---

## Características

- **100% nativo en Go (0 dependencias externas):** Binario compilado de arranque instantáneo y consumo mínimo de CPU/RAM.
- **Event-driven en tiempo real:** Escucha eventos de PipeWire/PulseAudio con `pactl subscribe` (sin polling constante) y reconexión automática si PipeWire se reinicia.
- **Auto-Slot inteligente para Stream Deck XL:** Deja tus teclas en `Slot: Auto` y las columnas/filas se sincronizan automáticamente por coordenadas `(row, column)` sin numerar nada manualmente.
- **Agrupación inteligente de aplicaciones:** Múltiples pestañas del navegador o flujos de una misma app ocupan un solo slot y se controlan al unísono.
- **Nombres limpios e iconos XDG:** Resuelve nombres genéricos (`WEBRTC VoiceEngine`, `ALSA plug-in [...]`, `Chromium`, `.exe` de Wine/Proton) y busca iconos PNG/SVG en tus temas de iconos Linux con caché en memoria.
- **Hold-to-repeat y pulsación larga:** Mantén presionado `Volume +` / `Volume -` para subir/bajar de forma continua; mantén presionado `Mute & Info` (`0.6s`) para restablecer el volumen a `100%` (o `50%`).
- **Paginación automática:** Si hay más aplicaciones sonando que slots en tu Deck, usa `Previous Page` / `Next Page`.
- **Control Master / Mic incluido:** Controla también el volumen/mute de tu salida principal (`@DEFAULT_SINK@`) y micrófono (`@DEFAULT_SOURCE@`).

---

## Layout recomendado para Stream Deck XL (4 × 8 = 32 teclas)

Simplemente arrastra las acciones dejando todas las teclas dinámicas en **`Slot: Auto`**:

```text
Col:     1         2         3         4         5         6         7         8
Row 1: [App +]   [App +]   [App +]   [App +]   [App +]   [App +]   [App +]   [App +]
Row 2: [Mute/Inf][Mute/Inf][Mute/Inf][Mute/Inf][Mute/Inf][Mute/Inf][Mute/Inf][Mute/Inf]
Row 3: [App -]   [App -]   [App -]   [App -]   [App -]   [App -]   [App -]   [App -]
Row 4: [Prev Pg] [Next Pg] [       ] [Master -][Master M][Master +][ Mic M  ][       ]
```

- Cada columna (1–8) forma un **canal vertical** que comparte el mismo color de acento por aplicación (ej. verde para Spotify, naranja para Firefox, índigo para Discord/Vesktop).
- Si solo están sonando 2 aplicaciones, las columnas 3–8 se quedan completamente en negro (o con etiqueta tenue si eliges `Empty Slots: Subtle Slot Label`).
- Cuando una 9ª aplicación comienza a sonar, `Next Page` se ilumina automáticamente (`1 / 2 (9)`).

*(También funciona con layouts compactos de 2 filas `[App +]` / `[App -]` o tiras horizontales sin configuración extra.)*

---

## Requisitos en Arch Linux

- **OpenDeck** (`opendeck`)
- **PipeWire con `pipewire-pulse`** (estándar en Arch Linux) o PulseAudio con `pactl` (`libpulse`)
- **Go >= 1.24** para compilar desde el código fuente
- *(Opcional)* `librsvg` (`rsvg-convert`) para rasterizar iconos de aplicaciones que solo distribuyan `.svg`

```bash
sudo pacman -S libpulse go
```

---

## Compilación e instalación

```bash
# Compilar binario nativo en com.kowalsky.opendeck-audio.sdPlugin/bin/opendeck-audio
make build

# Instalar copiando el bundle a ~/.config/opendeck/plugins/ (detecta también Flatpak)
make install

# O instalar mediante enlace simbólico (ideal para desarrollo)
make install-symlink

# Generar e instalar el perfil completo 4x8 ("Dynamic Audio XL") para tu Stream Deck XL
make install-profile
```

También puedes personalizar el nombre del perfil, el perfil de retorno o el layout (`back7` con 7 canales + botón volver arriba a la izquierda, o `full8` con las 8 columnas completas):

```bash
./scripts/install-profile.sh --name "Dynamic Audio XL" --back "Default" --layout back7
./scripts/install-profile.sh --name "Dynamic Audio XL Full" --back "Default" --layout full8
```

Después reinicia **OpenDeck** y selecciona el perfil **Dynamic Audio XL** (o arrastra las acciones desde la categoría **Dynamic Audio**).

### Otros comandos útiles

```bash
make test         # Ejecutar tests unitarios e integración
make vet          # Análisis estático de Go
make pack         # Empaquetar .streamDeckPlugin en dist/
make uninstall    # Desinstalar el plugin de OpenDeck
```

---

## Acciones incluidas

| Acción | UUID | Comportamiento |
| --- | --- | --- |
| **App: Mute & Info** | `com.kowalsky.opendeck-audio.app-mute` | Muestra icono, nombre, % y barra. Toque corto: Mute/Unmute. Mantener `0.6s`: Reset a `100%` (configurable). |
| **App: Volume +** | `com.kowalsky.opendeck-audio.app-vol-up` | Sube el volumen del slot (+5% por defecto). Mantener pulsado repite el ajuste. |
| **App: Volume -** | `com.kowalsky.opendeck-audio.app-vol-down` | Baja el volumen del slot (-5% por defecto). Mantener pulsado repite el ajuste. |
| **Apps: Previous Page** | `com.kowalsky.opendeck-audio.page-prev` | Retrocede a la página anterior de aplicaciones activas. |
| **Apps: Next Page** | `com.kowalsky.opendeck-audio.page-next` | Avanza a la página siguiente de aplicaciones activas. |
| **System: Master / Mic** | `com.kowalsky.opendeck-audio.master` | Controla `@DEFAULT_SINK@` (Master) o `@DEFAULT_SOURCE@` (Micrófono) en modo Mute, + o -. |

---

## Configuración global (Property Inspector)

Al seleccionar cualquier tecla del plugin en OpenDeck puedes ajustar los parámetros globales:

- **Hide paused / silent (corked) streams:** Oculta aplicaciones en pausa/silencio (activado por defecto).
- **Disappear Delay (seconds):** Tiempo de espera antes de desaparecer una app al pausarse/cerrarse (por defecto `3s`).
- **Group multiple streams per application:** Agrupa todos los flujos de una misma app en un solo slot.
- **Slot Order:** Orden estable por aparición (`Appearance`) o alfabético (`Alphabetical`).
- **Empty Slots:** Completamente en negro (`Completely Blank`) o indicador tenue (`Subtle Slot Label`).
- **Max Volume (%) / Default Step (%):** Límite máximo (`100%`–`200%`) e incremento por toque.
- **Ignored Apps:** Lista separada por comas de procesos de notificaciones/TTS que nunca deben ocupar un slot.
- **Active Audio Apps:** Panel en vivo dentro del Property Inspector mostrando los flujos detectados y su slot asignado.

---

## Changelog

Este proyecto sigue el estándar [Common Changelog](https://common-changelog.org/). Consulta [CHANGELOG.md](CHANGELOG.md).

## Licencia

[MIT](LICENSE)
