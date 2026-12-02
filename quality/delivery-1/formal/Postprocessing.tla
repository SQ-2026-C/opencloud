--------------------------- MODULE Postprocessing ---------------------------
(***************************************************************************)
(* Modelo A: maquina de estados de postprocesamiento de OpenCloud          *)
(*   services/postprocessing/pkg/postprocessing/postprocessing.go          *)
(*                                                                         *)
(* Una sola carga (upload). El entorno modela lo que la maquina puede      *)
(* recibir en produccion:                                                  *)
(*   - NATS JetStream entrega "al menos una vez": cualquier evento         *)
(*     PostprocessingStepFinished de un paso que ya se inicio puede        *)
(*     llegar (otra vez) en cualquier momento.                             *)
(*   - Los servicios de cada paso (antivirus, politicas, ...) pueden       *)
(*     responder cualquier resultado.                                      *)
(*   - ForeignSteps: eventos de pasos que NO estan en la configuracion     *)
(*     actual (p. ej. quedaron en NATS de una configuracion anterior).     *)
(*                                                                         *)
(* La constante Fixed selecciona:                                          *)
(*   FALSE -> el codigo tal como esta ("as-is")                            *)
(*   TRUE  -> la version corregida propuesta                               *)
(***************************************************************************)
EXTENDS Naturals, Sequences, FiniteSets

CONSTANTS
    StepNames,        \* nombres de pasos configurables (p. ej. policies, virusscan, delay)
    ForeignSteps,     \* nombres de pasos que no pertenecen a ninguna configuracion
    MaxSteps,         \* longitud maxima de la lista de pasos
    MaxRetriesBound,  \* MaxRetries se elige en 0..MaxRetriesBound
    Fixed             \* FALSE = codigo actual, TRUE = codigo corregido

ASSUME StepNames \cap ForeignSteps = {}
ASSUME MaxSteps \in Nat /\ MaxRetriesBound \in Nat /\ Fixed \in BOOLEAN

NONE     == "none"       \* Status.CurrentStep == "" (antes de Init)
FINISHED == "finished"   \* events.PPStepFinished

Outcomes   == {"continue", "retry", "abort", "delete"}
AllSteps   == StepNames \cup ForeignSteps

Range(s)       == {s[i] : i \in DOMAIN s}
Injective(s)   == \A i, j \in DOMAIN s : i # j => s[i] # s[j]
SeqsUpTo(S, n) == UNION {[1..k -> S] : k \in 0..n}
Min(S)         == CHOOSE x \in S : \A y \in S : x <= y

\* Configuraciones posibles de Steps. La version corregida valida (al cargar
\* la configuracion) que los nombres de los pasos sean unicos (hallazgo F3).
Configs == {s \in SeqsUpTo(StepNames, MaxSteps) : Fixed => Injective(s)}

VARIABLES
    steps,       \* pp.Steps                       (fijo tras Init)
    maxRetries,  \* config.MaxRetries              (fijo tras Init)
    current,     \* pp.Status.CurrentStep
    outcome,     \* pp.Status.Outcome
    failures,    \* pp.Failures
    started,     \* pasos para los que se publico StartPostprocessingStep
    \* --- variables fantasma (solo para especificar propiedades) ---
    passed,      \* pasos cuyo resultado "continue" fue procesado
    retriesOf,   \* reintentos procesados por cada paso
    exhausted,   \* TRUE si se aborto por agotar reintentos
    rejected     \* TRUE si la carga alguna vez termino con abort/delete

vars == <<steps, maxRetries, current, outcome, failures, started,
          passed, retriesOf, exhausted, rejected>>

TypeOK ==
    /\ steps \in SeqsUpTo(StepNames, MaxSteps)
    /\ maxRetries \in 0..MaxRetriesBound
    /\ current \in AllSteps \cup {NONE, FINISHED}
    /\ outcome \in Outcomes \cup {NONE}
    /\ failures \in Nat
    /\ started \subseteq StepNames
    /\ passed \subseteq AllSteps
    /\ retriesOf \in [AllSteps -> Nat]
    /\ exhausted \in BOOLEAN
    /\ rejected \in BOOLEAN

-----------------------------------------------------------------------------
(* Funciones auxiliares que reflejan el codigo Go                          *)

\* pp.next(cur): primer indice i con Steps[i] = cur y i+1 valido -> Steps[i+1];
\* si no existe -> finished(continue).                  (postprocessing.go: next)
NextOf(cur) ==
    LET idx == {i \in DOMAIN steps : steps[i] = cur /\ i + 1 \in DOMAIN steps}
    IN  IF idx = {} THEN FINISHED ELSE steps[Min(idx) + 1]

\* pp.step(s): fija CurrentStep, publica StartPostprocessingStep(s)
GoStep(s) ==
    /\ current' = s
    /\ outcome' = outcome
    /\ started' = started \cup {s}

\* pp.finished(o): fija CurrentStep = finished y Outcome = o
GoFinished(o) ==
    /\ current' = FINISHED
    /\ outcome' = o
    /\ started' = started

-----------------------------------------------------------------------------
(* Acciones                                                                *)

Init ==
    /\ steps \in Configs
    /\ maxRetries \in 0..MaxRetriesBound
    /\ current = NONE
    /\ outcome = NONE
    /\ failures = 0
    /\ started = {}
    /\ passed = {}
    /\ retriesOf = [s \in AllSteps |-> 0]
    /\ exhausted = FALSE
    /\ rejected = FALSE

\* BytesReceived -> pp.Init                              (postprocessing.go: Init)
Start ==
    /\ current = NONE
    /\ IF Len(steps) = 0 THEN GoFinished("continue") ELSE GoStep(steps[1])
    /\ UNCHANGED <<steps, maxRetries, failures, passed, retriesOf, exhausted, rejected>>

\* Eventos que el entorno puede entregar: cualquier resultado de cualquier paso
\* ya iniciado (reentrega de NATS) o de un paso ajeno a la configuracion.
CanDeliver(s) == s \in started \cup ForeignSteps

\* Que eventos acepta NextStep.
\*   as-is : todos, incluso despues de terminar (service.go no revisa Finished)
\*   fixed : solo el evento del paso en curso; el resto se ignora (hallazgo F1)
Accepts(s) ==
    IF Fixed THEN current \notin {NONE, FINISHED} /\ s = current
             ELSE current # NONE

\* PostprocessingStepFinished(s, o) -> pp.NextStep   (postprocessing.go: NextStep)
Deliver(s, o) ==
    /\ CanDeliver(s)
    /\ Accepts(s)
    /\ CASE o = "continue" ->
              LET n == NextOf(s) IN
              /\ IF n = FINISHED THEN GoFinished("continue") ELSE GoStep(n)
              \* fixed: el contador de fallos es por paso (hallazgo F2)
              /\ failures' = IF Fixed THEN 0 ELSE failures
              /\ UNCHANGED <<exhausted, rejected>>
         [] o = "retry" ->
              /\ failures' = failures + 1
              /\ IF failures + 1 > maxRetries
                   THEN /\ GoFinished("abort")
                        /\ exhausted' = TRUE
                        /\ rejected' = TRUE
                   ELSE \* pp.retry(): Outcome = retry, el paso se reinicia luego
                        /\ current' = current
                        /\ outcome' = "retry"
                        /\ started' = started
                        /\ UNCHANGED <<exhausted, rejected>>
         [] OTHER ->  \* abort, delete
              /\ GoFinished(o)
              /\ failures' = failures
              /\ rejected' = TRUE
              /\ UNCHANGED exhausted
    /\ passed' = IF o = "continue" THEN passed \cup {s} ELSE passed
    /\ retriesOf' = IF o = "retry" THEN [retriesOf EXCEPT ![s] = @ + 1] ELSE retriesOf
    /\ UNCHANGED <<steps, maxRetries>>

\* Carga terminada y sin mas eventos: estado final (evita deadlock artificial).
Done ==
    /\ current = FINISHED
    /\ UNCHANGED vars

Next ==
    \/ Start
    \/ \E s \in AllSteps, o \in Outcomes : Deliver(s, o)
    \/ Done

\* Supuesto de equidad para vivacidad: si hay un paso en curso, su servicio
\* termina respondiendo "continue" y NATS entrega ese evento.
HappyStep == current \in Range(steps) /\ Deliver(current, "continue")

Spec == Init /\ [][Next]_vars /\ WF_vars(Start) /\ WF_vars(HappyStep)

-----------------------------------------------------------------------------
(* Estados indeseables                                                     *)

Released == current = FINISHED /\ outcome = "continue"

\* S1. Un archivo solo se libera si TODOS los pasos configurados lo aprobaron.
AllStepsVetted == Released => Range(steps) \subseteq passed

\* S2. Un archivo rechazado (abort/delete o reintentos agotados) nunca se libera.
NoReleaseAfterRejection == Released => ~rejected

\* S3. El paso actual siempre es un paso configurado, o none/finished.
CurrentWellFormed == current \in Range(steps) \cup {NONE, FINISHED}

\* S4. Solo se aborta por reintentos si algun paso agoto SU presupuesto
\*     (config: "max_retries" es por paso).
RetryBudgetPerStep == exhausted => \E s \in AllSteps : retriesOf[s] > maxRetries

\* S5. (propiedad de accion) Una vez terminado, el resultado es definitivo.
FinalIsFinal == [][current = FINISHED => (current' = FINISHED /\ outcome' = outcome)]_vars

\* L1. Toda carga termina eventualmente.
Termination == <>(current = FINISHED)

\* L2. Toda carga termina y permanece terminada.
StableTermination == <>[](current = FINISHED)

\* Acota el modelo as-is: alli los reintentos despues de terminar siguen
\* incrementando contadores sin limite. El modelo corregido es finito sin esto.
Bounded == failures <= MaxRetriesBound + 2 /\ \A s \in AllSteps : retriesOf[s] <= MaxRetriesBound + 2

\* Testigos de no vacuidad: se ESPERA que TLC los viole (prueba que el modelo
\* corregido si libera, rechaza y agota reintentos; no pasa por vacuidad).
NeverReleased  == ~Released
NeverRejected  == ~rejected
NeverExhausted == ~exhausted

=============================================================================
