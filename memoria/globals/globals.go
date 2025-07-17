package globals
import(
	"time"
	"sync"
)

type Config struct {
	PortMemory			int		`json:"port_memory"`
	IPMemory			string	`json:"ip_memory"`
	MemorySize			int		`json:"memory_size"`
	PageSize			int		`json:"page_size"`
	EntriesPerPage		int		`json:"entries_per_page"`
	NumberOfLevels		int		`json:"number_of_levels"`
	MemoryDelay			int 	`json:"memory_delay"`
	SwapfilePath		string	`json:"swapfile_path"`
	SwapDelay			int		`json:"swap_delay"`
	LogLevel			string	`json:"log_level"`
	DumpPath			string	`json:"dump_path"`
	ScriptPath			string	`json:"script_path"`
}

var ClientConfig *Config


//============ Estructuras ===========================

//del Handshake con Kernel
type InfoInstruccionesProceso struct {
	Pcb     PCB    `json:"pcb"`
	Tamanio int    `json:"tamanio"`
	Path    string `json:"path"`
}

//del Handshake con CPU
type InfoProceso struct {
	Pcb             PCB         `json:"pcb"`
	Tamanio         int         `json:"tamanio"` //en Bytes
	IndicesPorPagina [][]int 	`json:"indicesPorPagina"`
}

// type Proceso struct {
// 	Pcb             PCB         `json:"pcb"`
// 	Tamanio         int         `json:"tamanio"`
// 	Path            string      `json:"path"`
// 	TablaDePaginas  *TablaNivel  // Raíz de la tabla de páginas
// 	PaginasTotales  int          // Cantidad total de páginas que usa el proceso
// 	IndicesPorPagina [][]int   	`json:"indicesPorPagina"`
// }

type PCB struct {
    Pid                 int                `json:"pid"`
    Pc                  int                `json:"pcb"`
    Mtiempo             [TOTAL_ESTADOS]int `json:"mt"`
    Mestado             [TOTAL_ESTADOS]int `json:"me"`
    TiempoEstado        int64
    TiempoEntradaEstado time.Time
    Motivo              string
    Estimacion          float64
}

type EntradaTabla struct {
	Presente    bool
	Marco       int         // Si está presente, a qué marco apunta
	Subtabla    *TablaNivel // nil si es el último nivel
}

type TablaNivel map[int]*EntradaTabla

type TablaPorProceso struct{ //una por PID
	TablaRaiz TablaNivel
	PaginasTotales int	 //revisar si se guarda este dato!!!
	//logs metricas
}

type ProcesoSWAP struct {
	Pcb         PCBSWAP
	Tamanio     int32
	PathLen     int32 
	PaginasTot  int32
}

type InfoProcesoSWAP struct {
	Pid         int
	Base 	  	int64
	Limite 	  	int64
}

type PCBSWAP struct {
	Pid                 int32
	Pc                  int32
	Mtiempo             [5]int32
	Mestado             [5]int32
	TiempoEstado        int64
	TiempoEntradaEstado int64
}


type Metricas struct {
    AccesosTP	     int // Cantidad de accesos a Tablas de Páginas
    Instrucciones    int // Cantidad de instrucciones solicitadas
    BajadasSwap      int // Cantidad de bajadas a SWAP (descargas)
    SubidasMemoria   int // Cantidad de subidas a memoria principal
    Lecturas         int // Cantidad de lecturas de memoria
    Escrituras       int // Cantidad de escrituras de memoria
}

//====================================================


const TOTAL_ESTADOS = 8 //se harcodea el valor (viene asi desde kernel)



// Memoria de usuario
var MemoriaFisica []byte //Un slice (vector) de la memoria fisica


// Tablas de páginas
var TablasDeMemoria = make(map[int]*TablaPorProceso) //Tabla de PID a Tabla Raiz del proceso

// Instrucciones por proceso (pid), archivo de pseudocódigo
var InstruccionesPorProceso = make(map[int][]string)


var TotalFrames int
var BitmapMarcos []bool // false = libre


// Mutexes para evitar race conditions
var MutexMemoriaFisica sync.Mutex
var MutexTablasDeMemoria sync.RWMutex
var MutexInstruccionesPorProceso sync.RWMutex
var MutexMetricasPorProceso sync.RWMutex
var MutexArchivoSwap sync.Mutex
var MutexProcesosEnSwap sync.RWMutex

// Métricas por proceso (PID, métricas)
var MetricasPorProceso = make(map[int]Metricas)

// Procesos en SWAP
var ProcesosEnSwap = make(map[int]*InfoProcesoSWAP) // PID -> Proceso

