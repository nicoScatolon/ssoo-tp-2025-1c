package globals
import(
	"time"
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
var InstruccionesProcesos = make(map[int][]string)


//============ Estructuras ===========================

type InfoProceso struct {
	Pcb             PCB         `json:"pcb"`
	Tamanio         int         `json:"tamanio"`
	IndicesPorPagina [][]int `json:"indicesPorPagina"`
}
type Proceso struct {
	Pcb             PCB         `json:"pcb"`
	Tamanio         int         `json:"tamanio"`
	Path            string      `json:"path"`
	TablaDePaginas  *TablaNivel // Raíz de la tabla de páginas
	PaginasTotales  int         // Cantidad total de páginas que usa el proceso
	PaginasEnSwap   map[int]int // página lógica -> offset en SWAP (si está suspendido)
}

type PCB struct {
	Pid                 int                `json:"pid"`
	Pc                  int                `json:"pcb"`
	Mtiempo             [TOTAL_ESTADOS]int `json:"mt"`
	Mestado             [TOTAL_ESTADOS]int `json:"me"`
	TiempoEstado        int64
	TiempoEntradaEstado time.Time
}

type EntradaTabla struct {
	Presente    bool
	Marco       int         // Si está presente, a qué marco apunta
	Subtabla    *TablaNivel // nil si es el último nivel
}

type TablaNivel map[int]*EntradaTabla


type TablaPorProceso struct{
	TablaRaiz TablaNivel
	PaginasTotales int
	PaginasEnSwap  map[int]int
	//logs metricas
}

type MetricasProceso struct {
    AccesosTablas    int // Cantidad de accesos a Tablas de Páginas
    Instrucciones    int // Cantidad de instrucciones solicitadas
    BajadasSwap      int // Cantidad de bajadas a SWAP (descargas)
    SubidasMemoria   int // Cantidad de subidas a memoria principal
    Lecturas         int // Cantidad de lecturas de memoria
    Escrituras       int // Cantidad de escrituras de memoria
}

//====================================================


var TablasDeMemoria = make(map[int]*TablaPorProceso) //Tabla de PID a Tabla Raiz del proceso

const TOTAL_ESTADOS = 8 //se harcodea el valor (viene asi desde kernel)


var MemoriaFisica []byte //Un slice (vector) de la memoria fisica
var TotalFrames int
var BitmapMarcos []bool // false = libre