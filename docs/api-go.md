# Riferimento dell'API Go

Il modulo `github.com/bilo1967/dit-asrlib` richiede Go 1.26. Il pacchetto radice si chiama `asr`. Importare `kroko` per aprire il motore locale e `voicecommands` per applicare le sostituzioni al testo riconosciuto.

## Contratto comune `asr`

```go
type Recognizer interface {
    SampleRate() int
    Capabilities() Capabilities
    Run(ctx context.Context, audio <-chan []float32, onResult func(Result)) error
    Close()
}

type Result struct {
    Text  string
    Final bool
}

type Capabilities struct {
    HotWords      bool
    PerPhraseBias bool
}

type HotWord struct {
    Phrase string
    Bias   *float64
}
```

| Metodo | Contratto |
| --- | --- |
| `SampleRate() int` | Frequenza di campionamento richiesta, in Hz. L'applicazione acquisisce l'audio ed esegue l'eventuale ricampionamento. |
| `Capabilities() Capabilities` | `HotWords` indica il supporto per parole o espressioni nel decoder. `PerPhraseBias` indica il supporto per i pesi individuali. |
| `Run(ctx, audio, onResult) error` | Esegue una sessione bloccante. Accetta PCM mono `float32` tra `-1` e `1`. Ogni invio cede la proprietà dei campioni, quindi il produttore deve usare un altro buffer per i campioni successivi. Al massimo una sessione per istanza. |
| `Close()` | Libera il modello e interrompe la sessione attiva. |

Il produttore chiude il canale `audio` per terminare normalmente e ricevere i risultati pendenti. Per abbandonare la sessione, cancellare il suo contesto. Un produttore asincrono deve smettere di inviare anche quando `Run` ritorna prima della chiusura del canale. Usare un segnale di fine o cancellare il contesto condiviso con il produttore al ritorno di `Run`.

I callback vengono eseguiti in serie e terminano prima che `Run` ritorni. Passare `nil` per scartare i risultati. Un callback lento rallenta il flusso. Con `Final == false`, il nuovo testo sostituisce il parziale corrente. Con `Final == true`, il testo chiude il segmento e il parziale va azzerato. Per Kroko, concatenare i definitivi così come arrivano e aggiungere il parziale solo per l'anteprima. Conservare spazi e punteggiatura, che possono comparire all'inizio del segmento successivo. Anche una parola può essere divisa tra segmenti.

`HotWord.Phrase` contiene una parola o una breve espressione. Un `Bias` pari a `nil` eredita il valore del motore. Un puntatore esprime un peso esplicito, anche zero o negativo se supportato. Unità e limiti dipendono dal motore. Per gli errori che espongono `asr.ErrUnsupportedFeature`, usare `errors.Is(err, asr.ErrUnsupportedFeature)`.

## Apertura e configurazione di Kroko

`kroko.Open(ctx context.Context, opts Options) (*Recognizer, error)` apre un modello già presente su disco e attende che il server sia pronto. `*kroko.Recognizer` implementa `asr.Recognizer`, accetta audio a `kroko.SampleRate` (16.000 Hz) e aggiunge `HotWordsStatus() HotWordsStatus`.

Il contesto passato a `Open` vale per tutta la vita del server. Per riusare l'istanza durante un cambio di microfono, creare un contesto separato per ogni `Run`, terminare la sessione corrente, attendere il ritorno di `Run` e aprirne una nuova sullo stesso modello. Il cambio di modello o di configurazione del decoder richiede una nuova chiamata a `Open`. Chiamare `Close` al termine dell'uso. In Kroko si può chiamare `Close` più volte o mentre `Run` è in corso.

| Campo di `kroko.Options` | Valore e uso |
| --- | --- |
| `BaseDir string` | Directory base dell'applicazione. Kroko cerca l'eseguibile e le DLL in `kroko-pro/`, i modelli in `models/` e gli override in `config/parameters.json`. La stringa vuota usa la directory corrente. |
| `Config kroko.Config` | Se interamente a zero, `Open` usa `DefaultConfig()`. Per cambiare un campo, partire da `cfg := kroko.DefaultConfig()`. |
| `Runtime kroko.RuntimeTuning` | Override di `MaxBatchSize`, `WarmUp` e `NumThreads`. Ogni valore è un puntatore a `int`. Un campo `nil` usa il valore dichiarato nel file degli override o il default. |
| `Key string` | Chiave richiesta dai modelli Pro. Con un modello Community viene ignorata. |
| `HotWords []asr.HotWord` | Lista di frasi in chiaro. Una lista vuota lascia le hotword disattivate. |
| `HotWordBoost float64` | Bias globale positivo e finito, rappresentabile come `float32`. Zero seleziona il valore predefinito `1.5`. |
| `Tokenizer string` | `"dynamic"` (anche con stringa vuota) o `"greedy"`. |

`kroko.Config` ha i seguenti campi. I nomi tra parentesi sono le chiavi JSON, utilizzabili quando l'applicazione salva la propria configurazione.

| Campo | Valore predefinito |
| --- | --- |
| `Model string` (`model`) | `"64"`, italiano Community 64-L. |
| `Rule1MinTrailingSilence float32` (`rule1MinTrailingSilence`) | `0.25` s di silenzio finale per la regola 1. |
| `Rule2MinTrailingSilence float32` (`rule2MinTrailingSilence`) | `0.125` s di silenzio finale per la regola 2. |
| `Rule3MinUtteranceLength float32` (`rule3MinUtteranceLength`) | `10` s di durata minima per la regola 3. |

`Config.Validate() error` controlla che il modello appartenga al catalogo e che le tre soglie siano finite e in `(0, 120]` secondi. Il runtime avvia l'endpointing con queste soglie. Il formato e i controlli di `parameters.json` sono descritti nelle [note su Kroko](implementazione-kroko.md#parametri-del-runtime).

## Modelli e download

`kroko.ModelForID(id string) (Model, error)` accetta il nome esatto di un archivio del catalogo. Gli alias `""`, `"64"`, `"128"` e `"pro32"` selezionano rispettivamente l'italiano Community 64-L (i primi due), l'italiano Community 128-L e l'italiano Pro 32-L versione 001. Un ID sconosciuto restituisce un errore.

`Model` espone `ID` (nome dell'archivio), `Language` (nome della lingua), `Label` (etichetta della variante) e `Pro` (modello con licenza).

| Funzione o metodo | Uso |
| --- | --- |
| `kroko.Models() []Model` | Restituisce una copia del catalogo, in ordine di visualizzazione. |
| `Model.Path(base string) string` | Percorso dell'archivio in `models/kroko/`. Il Pro italiano 001 usa `models/kroko-it/pro-32/`. |
| `Model.URL() string` | URL del modello. Community su Hugging Face, Pro sul sito Kroko. |
| `Model.Cached(base string) bool` | Controlla presenza, metadati e marcatore di verifica. Per il Pro italiano 001 accetta anche dimensione nota e intestazione valida. Il controllo ordinario del marcatore confronta la dimensione corrente con quella registrata. |
| `DownloadModel(ctx context.Context, client *http.Client, url, path string, model Model, progress func(int64, int64)) error` | Scarica e verifica l'archivio. Passare un client HTTP, per esempio `http.DefaultClient`, e normalmente `model.URL()` e `model.Path(base)`. Il callback facoltativo riceve byte ricevuti e byte totali. Il totale può essere `-1` durante il download se il server omette la lunghezza. |

Risolvere l'ID e preparare il modello prima di chiamare `Open`. Usare lo stesso ID in `Options.Config.Model`. Il download è cancellabile e può avere un contesto distinto da quello del riconoscitore.

## Hotword e diagnostica

Kroko normalizza le frasi in Unicode NFC, compatta gli spazi e conserva maiuscole e minuscole. `Open` rifiuta frasi vuote, duplicate dopo la normalizzazione, con ritorni a capo, NUL o UTF-8 non valido. Una grafia che il vocabolario non può rappresentare produce un errore di apertura.

| `Bias` | Effetto in Kroko |
| --- | --- |
| `nil` | Eredita `HotWordBoost`. |
| Positivo | Favorisce la sequenza con il valore indicato, in sostituzione del globale. |
| Negativo | Penalizza la sequenza con il valore indicato, in sostituzione del globale. |
| Puntatore a zero | Disattiva la voce. Lo stato la riporta con `Disabled == true`. |

I pesi individuali devono essere finiti, compresi tra `-5` e `5` inclusi. Un peso diverso da zero deve restare diverso da zero anche convertito a `float32`. Il bias modifica il punteggio di decodifica, quindi la penalità riduce la preferenza del decoder per la grafia.

`HotWordsStatus()` restituisce una copia dello stato calcolato all'avvio, incluse le sequenze. È disponibile sia su `*Recognizer` sia su `*Process`. Quando `Open` rileva una configurazione hotword non applicabile, restituisce un errore e chiude il processo. Per le diagnosi di configurazioni parzialmente applicabili si può leggere lo stato sul processo restituito da `StartProcess`.

| Struttura | Campi |
| --- | --- |
| `HotWordsStatus` | `Model` è l'ID effettivo. `VocabularySize` conta i token e `VocabularyWarning` riporta problemi di estrazione o cache. `Mode` vale `off`, `loaded`, `unconfirmed` o `error`. `Tokenization` indica il metodo richiesto effettivo, `Entries` contiene il dettaglio, `Loaded` conta le **sequenze** confermate e `Error` descrive un problema generale. |
| `HotWordStatus` | `Line` è la riga a partire da 1 nella lista passata al compilatore. `Phrase` è la forma normalizzata. `Score` è il peso effettivo. `Disabled` indica il peso zero. `Tokenization` può valere anche `dynamic-fallback`. `Sequences` contiene le sequenze generate. `Error` descrive un problema della singola voce. |

Su un runtime privo delle opzioni necessarie, `Open` con una lista non vuota restituisce un errore compatibile con `asr.ErrUnsupportedFeature` se il server arriva allo stato pronto. Senza hotword si può aprire il modello e interrogare le capacità del runtime installato.

## API Kroko per il trasporto desktop

`StartProcess(ctx context.Context, base string, model Model, cfg Config, key string, hotWords ...HotWords) (*Process, error)` avvia il server e attende che risponda. Passare un percorso base assoluto, un `Model` risolto dal catalogo, un `Config` valido e al massimo un blocco `HotWords`. Il contesto governa la vita del processo. `Process.Close()` termina il figlio e ne attende l'uscita, anche con chiamate ripetute o concorrenti. `Process.HotWordsStatus()` restituisce la diagnostica descritta sopra.

| API per le hotword di basso livello | Uso |
| --- | --- |
| `HotWords` | `Text string` contiene una frase per riga. `Boost float64` è il bias globale. `Tokenization string` seleziona il metodo. `Biases map[string]float64` associa i pesi a frasi già normalizzate. Le chiavi JSON sono `text`, `boost`, `tokenization` e `biases`. |
| `DefaultHotWords() HotWords` | Lista vuota, bias `1.5` e metodo `dynamic`. |
| `HotWords.EffectiveTokenization() string` | Risolve la stringa vuota in `dynamic`. |
| `HotWords.Validate() error` | Verifica metodo, bias globale positivo, UTF-8, assenza di NUL e valori individuali. |
| `NormalizeHotWordPhrase(phrase string) string` | Restituisce la chiave NFC con spazi normalizzati e maiuscole conservate. |

`RunAudio(conn Stream, process *Process, model Model, loadMs int64, diagnostics Diagnostics) error` gestisce il trasporto desktop in PCM mono a 16 kHz, interi a 16 bit little-endian. La libreria prende in carico `conn` fino al ritorno. Il chiamante conserva la responsabilità di chiudere il `Process`.

`Stream` richiede `Context() context.Context`, `Receive() ([]byte, error)`, `SendJSON(any) error` e `Close() error`. `Close` deve cancellare il contesto e sbloccare ricezione e invio. Il frame di un solo byte `{1}` richiede il flush. I frame audio vuoti o di lunghezza dispari vengono ignorati.

| Pacchetto JSON | Campi e significato |
| --- | --- |
| `ready` | `model` è l'etichetta, `language` la lingua e `loadMs` il valore fornito dal chiamante. Il collegamento è aperto. |
| `interim` | `text` contiene il parziale corrente. |
| `final` | `text` e `tokenText` contengono il segmento definitivo con gli spazi originali. |
| `done` | Il decoder ha completato il flush. |
| `error` | `message` descrive l'errore. `RunAudio` tenta di inviarlo una volta prima della chiusura, quindi il chiamante evita un secondo invio. Se il contesto di `Stream` è già cancellato, il ritorno è `nil`. |

`Diagnostics.Record func(kind string, payload any) error` riceve `asr-interim` o `asr-final` e un oggetto con `raw` per i testi non vuoti. `Diagnostics.FinalSegment func(raw string) error` riceve il testo definitivo. Sono entrambi facoltativi, girano nel lettore dei risultati e i loro errori vengono ignorati.

## Comandi vocali

`voicecommands.Command` ha i campi `Trigger string` e `Replacement string`, serializzati come `t` e `r` nel formato `voice-commands.json`. L'applicazione legge il dizionario e lo passa a `voicecommands.New(commands []Command) *Replacer`.

`Replacer.Replace(text string) string` riconosce le espressioni complete senza distinguere maiuscole e minuscole. Privilegia le espressioni più lunghe e, a parità di trigger, la prima regola. Il comando può assorbire un segno di punteggiatura adiacente per lato, con gli eventuali spazi o tab intermedi. Il marcatore `#M` seguito da eventuali spazi o tab trasforma in maiuscolo la prima lettera che segue. Un `Replacer` costruito con `New` si può condividere tra goroutine.

Applicare `Replace` al testo assemblato quando un comando può attraversare il confine tra due segmenti. Le hotword agiscono invece durante la decodifica.

[README](../README.md) · [Implementazione Kroko](implementazione-kroko.md)
