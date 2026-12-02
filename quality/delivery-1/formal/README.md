# Métodos formales — Componente 6a (máquina de estados de postprocesamiento)

Model checking con **TLA+ / TLC** sobre un modelo de `services/postprocessing/pkg/postprocessing/postprocessing.go`.

## Qué se afirma

> Para toda lista de hasta 3 pasos sobre {policies, virusscan, delay} (con o sin duplicados), todo `MaxRetries ∈ 0..2`
> y **toda** secuencia de eventos que NATS pueda (re)entregar, el modelo **corregido** nunca llega a un estado indeseable
> y toda carga termina. El modelo **as-is** (fiel al código actual) sí llega a ellos; TLC entrega el contraejemplo.

También se verificó el modelo corregido en un alcance mayor: 4 pasos y `MaxRetries ∈ 0..3`.

Esto es una verificación **del modelo**, acotada al alcance indicado (hipótesis de alcance pequeño). La relación con el
código se sostiene con la tabla de correspondencia de abajo y con las pruebas Go que reproducen cada contraejemplo.

## Archivos

| Archivo | Contenido |
|---|---|
| `Postprocessing.tla` | Modelo. La constante `Fixed` selecciona el código actual (`FALSE`) o el corregido (`TRUE`) |
| `AsIs_<prop>.cfg` | Una propiedad por archivo, entorno con reentrega de NATS y eventos de pasos ajenos (`thumbnails`) |
| `AsIsRedelivery_<prop>.cfg` | Igual, pero **solo** con la reentrega "al menos una vez" de NATS (sin pasos ajenos) |
| `Fixed_All.cfg`, `Fixed_Large.cfg` | Modelo corregido, todas las propiedades |
| `Fixed_Witness_*.cfg` | Testigos de no vacuidad: **deben** fallar (prueban que el modelo corregido sí libera, rechaza y agota reintentos) |
| `run-tlc.sh` | Ejecuta todo (`bash run-tlc.sh`) o una selección (`bash run-tlc.sh Fixed_All.cfg`); salidas en `results/` |

Desde VS Code: abrir `Postprocessing.tla` y usar *TLA+: Check model with TLC* eligiendo el `.cfg`.

## Correspondencia modelo ↔ código

| Modelo (TLA+) | Código Go (`postprocessing.go` / `service.go`) |
|---|---|
| `steps`, `maxRetries` | `pp.Steps`, `config.MaxRetries` |
| `current`, `outcome`, `failures` | `pp.Status.CurrentStep`, `pp.Status.Outcome`, `pp.Failures` |
| `NONE` / `FINISHED` | `""` antes de `Init` / `events.PPStepFinished` |
| `Start` | `BytesReceived` → `pp.Init` |
| `Deliver(s, o)` | `PostprocessingStepFinished{FinishedStep: s, Outcome: o}` → `pp.NextStep` (service.go `handleEvent`, que **no** revisa si ya terminó) |
| `NextOf(s)` | `pp.next(s)`: primer índice con ese nombre |
| `GoStep` / `GoFinished` | `pp.step` / `pp.finished` |
| rama `retry` | `Failures++`; si `> MaxRetries` → `finished(abort)`; si no, `pp.retry()` |
| `CanDeliver(s)`: `s ∈ started ∪ ForeignSteps` | NATS JetStream: entrega al menos una vez; un evento de cualquier paso ya iniciado puede volver a llegar |
| paso `delay` | `pp.Delay` llama `pp.next(delay)`: equivale a `Deliver(delay, continue)` |

Fuera del modelo: tiempos y `BackoffDuration` (F4 es aritmético y lo cubre TC-PP-29), contenido de los eventos (Q8)
y la persistencia, el *ack* y el borrado del servicio 6b (F5, F6).

## Propiedades (estados indeseables)

| ID | Propiedad | Fórmula |
|---|---|---|
| S1 | Un archivo solo se libera si todos los pasos configurados lo aprobaron | `AllStepsVetted` |
| S2 | Un archivo rechazado (abort/delete o reintentos agotados) nunca se libera | `NoReleaseAfterRejection` |
| S3 | El paso actual es un paso configurado, `none` o `finished` | `CurrentWellFormed` |
| S4 | Solo se aborta por reintentos si un paso agotó **su** presupuesto (`max_retries` es por paso) | `RetryBudgetPerStep` |
| S5 | Una vez terminado, el resultado es definitivo | `FinalIsFinal` (propiedad de acción) |
| L1 | Toda carga termina eventualmente | `Termination` = `<>(current = finished)` |
| L2 | Toda carga termina y permanece terminada | `StableTermination` = `<>[](current = finished)` |

Supuesto de equidad para L1 y L2: si hay un paso en curso, su servicio termina respondiendo `continue` y NATS entrega
ese evento (`WF_vars(HappyStep)`).

## Resultados (27-nov-2026, TLC de la extensión VS Code)

| Propiedad | As-is | As-is, solo reentrega NATS | Corregido | Hallazgo / prueba Go |
|---|---|---|---|---|
| S1 | ❌ `continue(thumbnails)` en `policies` → liberado sin revisar | ✅ se cumple (23 121 estados): solo falla con eventos de pasos ajenos | ✅ | F1 / TC-PP-19 |
| S2 | ❌ | ❌ `retry` agota → `abort`; reentrega `continue(policies)` → **liberado** | ✅ | F1 / TC-PP-21 |
| S3 | ✅ (117 096 estados) | — | ✅ | — |
| S4 | ❌ | ❌ `[policies, delay]`, max 1: un reintento en cada paso → `abort` | ✅ | F2 / TC-PP-14 |
| S5 | ❌ | ❌ `delay` termina; un `retry` reentregado cambia el resultado a `retry` | ✅ | F1 / TC-PP-21 |
| L1 | ❌ | ❌ `[policies, policies]`: `continue` reinicia `policies` para siempre | ✅ | F3 / TC-PP-22 |
| L2 | ❌ | ❌ carga terminada "resucita" con un evento reentregado | ✅ | F1 |

Corregido: `Fixed_All` con 1 992 estados distintos y profundidad 11; `Fixed_Large` con 63 464 estados y profundidad 18.
Ninguno reporta errores. Los tres testigos de no vacuidad se violan, como se espera.

## Corrección (modelo `Fixed = TRUE`) y su equivalente en Go

1. **Ignorar eventos que no son del paso en curso o que llegan después de terminar** (F1). En `NextStep`:
   `if pp.Status.CurrentStep == events.PPStepFinished || ev.FinishedStep != pp.Status.CurrentStep { return nil }`.
   El servicio no debe publicar nada en ese caso. Esto corrige S1, S2, S5 y L2.
2. **Contador de fallos por paso** (F2). Hacer `pp.Failures = 0` al avanzar de paso en `next`. Corrige S4.
3. **Validar que los nombres de los pasos sean únicos** al cargar la configuración (F3). Corrige L1.
