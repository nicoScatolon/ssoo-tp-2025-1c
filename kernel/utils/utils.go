package utils

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
	"sort"

	//"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	//"github.com/sisoputnfrba/tp-golang/kernel/dispositivos"
	"github.com/sisoputnfrba/tp-golang/kernel/globals"
	connectionUtils "github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

// ---------------CONSTANTES---------------
const (
	//ESTADO_SIN_INICIALIZAR = iota
	ESTADO_NEW = iota
	ESTADO_READY
	ESTADO_EXECUTE
	ESTADO_BLOCKED
	ESTADO_SUSP_READY
	ESTADO_SUSP_BLOCKED
	ESTADO_EXIT
)
const TOTAL_ESTADOS = 7

// ---------------ESTRUCTURAS---------------
type Proceso struct {
	Pcb     PCB    `json:"pcb"`
	Tamanio int    `json:"tamanio"`
	Path    string `json:"path"`
}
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
type HandshakeIo struct {
	Nombre string `json:"nombre"`
	IP     string `json:"ip"`
	Puerto int    `json:"puerto"`
}
type HandShakeCPU struct {
	Identificador string `json:"identificador"`
	IP            string `json:"ip"`
	Puerto        int    `json:"puerto"`
}
type AvisoFinIO struct {
	Nombre string `json:"nombre"` // nombre del IO
}
type DispositivoIO struct {
	Nombre         string
	IP             string
	Puerto         int
	Ocupado        bool
	ColaBloqueados []*ProcesoIo // Lista de Procesos bloqueados esperando este IO
}
type ProcesoIo struct {
	NombreIO string `json:"nombreio"`
	Pid      int    `json:"pid"`
	Duracion int    `json:"duracion"`
}
type GestorRespuestas struct {
	mu      sync.Mutex
	canales map[int]chan ResultadoCPU
}
type ColaProcesos struct {
	mutex    sync.Mutex
	procesos []*Proceso
}
type ColaPID struct {
	mutexColaPID sync.Mutex
	pids         []int
}
type CPU struct {
	ID        string
	IP        string
	Puerto    int
	Ocupada   bool
	PIDActual int
}
type ResultadoCPU struct {
	Pid        int    `json:"pid"`
	Pc         int    `json:"pc"`
	Motivo     string `json:"motivo"`
	Argumento1 string `json:"argumento1"`
	Argumento2 int    `json:"argumento2"`
}

// ---------------VARIABLES---------------
var (
	modulosIO = make(map[string]*DispositivoIO)
	mutexIO   sync.Mutex
)
var (
	nextPID  = 1
	pidMutex sync.Mutex
)
var (
	cpusConectadas = make(map[string]*CPU)
	cpuMutex       sync.Mutex
)

var (
	CpuLibreChan = make(chan struct{}, 1) // Canal para avisar que hay CPU libre
	ReadyChan    = make(chan struct{}, 1) // Canal para avisar que hay proceso READY
)
var (
	ProcesoABlocked = make(chan int) // PID de procesos que pasan a BLOCKED
	FinDeIO         = make(chan int) // PID de procesos que finalizan IO
	IODisponible    = make(chan string)
	Motivo          = make(chan bool)
)

// Usamos un canal con buffer 1 para no bloquear al emisor si ya hay un aviso pendiente
var NuevoProcesoEnNew = make(chan struct{}, 5)
var IniciarLargoPlazoChan = make(chan struct{})
var ColasEstados = make(map[int]*ColaProcesos)
var NotificarLargoPlazo = make(chan struct{}, 5)
var gestorRespuestas = NuevoGestorRespuestas()
var Logger *slog.Logger
var ColaExit = ColaPID{}
var ColaDumpMemory = ColaPID{}
var ColaIO = ColaPID{}
var ColaInitProc = ColaPID{}

// ---------------Inicializar---------------
func InitLogger(nivel string) {
	logFile, err := os.OpenFile("logsKernel.log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0666)
	if err != nil {
		panic("No se pudo abrir el archivo de logs: " + err.Error())
	}

	multiWriter := io.MultiWriter(os.Stdout, logFile)
	var logLevel slog.Level

	switch nivel {
	case "DEBUG":
		logLevel = slog.LevelDebug
	case "INFO":
		logLevel = slog.LevelInfo
	case "WARN":
		logLevel = slog.LevelWarn
	case "ERROR":
		logLevel = slog.LevelError
	default:
		logLevel = slog.LevelInfo
	}

	handler := slog.NewTextHandler(multiWriter, &slog.HandlerOptions{
		Level:     logLevel,
		AddSource: false,
	})

	Logger = slog.New(handler)
}

func init() {
	globals.ClientConfig = &globals.Config{}

	err := connectionUtils.IniciarConfiguracion("configKernel/config.json", globals.ClientConfig)
	if err != nil {
		Logger.Error("Error al cargar configuracion: " + err.Error())
		panic("Abortando por error de configuracion")
	}
	InitLogger(globals.ClientConfig.LogLevel)
}

func ConfigurarLogger() {
	logFile, err := os.OpenFile("logsKernel.log", os.O_CREATE|os.O_APPEND|os.O_RDWR, 0666)
	if err != nil {
		Logger.Error("Error al realizar ConfigurarLogger: " + err.Error())
		panic("error fatal: configuración inválida")
	}
	mw := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(mw)
}

// Esto lo que hace es asociar a cada estado una cola, vamos a tener una cola por estado
func InitColas() {
	ColasEstados[ESTADO_NEW] = &ColaProcesos{}
	ColasEstados[ESTADO_READY] = &ColaProcesos{}
	ColasEstados[ESTADO_EXECUTE] = &ColaProcesos{}
	ColasEstados[ESTADO_BLOCKED] = &ColaProcesos{}
	ColasEstados[ESTADO_SUSP_READY] = &ColaProcesos{}
	ColasEstados[ESTADO_SUSP_BLOCKED] = &ColaProcesos{}
	ColasEstados[ESTADO_EXIT] = &ColaProcesos{}
}
func InicializarLargoPlazo() {
	go func() {
		fmt.Print("Presione Enter") // No tenemos que loggear esto, sino que lo muestre por consola
		bufio.NewReader(os.Stdin).ReadBytes('\n')
		IniciarLargoPlazoChan <- struct{}{}
		Logger.Debug("Mensaje enviado (chan) para inicializar plan. largo plazo")
	}()
	ConfigKernel := globals.ClientConfig
	if ConfigKernel == nil {
		Logger.Error("Error al inicializar configuración: configuración no cargada")
		panic("Error fatal: configuración no cargada")
	}
	switch ConfigKernel.ReadyIngressAlgorithm {
	case "FIFO":
		go PlanificarLPConFIFO()
	case "PMCP":
		go PlanificarLPConPMCP()
	default:
		Logger.Error(fmt.Sprintf("Algoritmo de planificación no válido: %s", ConfigKernel.ReadyIngressAlgorithm))
		panic("Error fatal: algoritmo de planificación inválido")
	}
}
func InicializarCortoPlazo() {
	ConfigKernel := globals.ClientConfig
	if ConfigKernel == nil {
		Logger.Error("Error al inicializar configuración: configuración no cargada")
		panic("Error fatal: configuración no cargada")
	}
	switch ConfigKernel.SchedulerAlgorithm {
	case "FIFO":
		go PlanificarCPConFIFO()
	case "SJF":
		go PlanificarCPConSJF()
	case "SRT":
		go PlanificarCPConSRT()
	default:
		Logger.Error(fmt.Sprintf("Algoritmo de planificación no válido: %s", ConfigKernel.ReadyIngressAlgorithm))
		panic("Error fatal: algoritmo de planificación inválido")
	}
}

// ---------------Procesos---------------
func ProcesoInicial() {
	// Validación de argumentos
	if len(os.Args) < 3 {
		Logger.Error("Uso: <ejecutable> <archivo_pseudocodigo> <tamaño_memoria>")
		os.Exit(1)
	}

	archivo := os.Args[1]
	tamanioStr := os.Args[2]

	tamanioarchivo, err := strconv.Atoi(tamanioStr)
	if err != nil {
		Logger.Error("Tamaño inválido: " + err.Error())
		os.Exit(1)
	}

	// Crear el proceso inicial (estructura PCB + metadatos)
	primerproceso := CrearProceso(archivo, tamanioarchivo)

	// Encolar directamente en NEW
	ColasEstados[ESTADO_NEW].Encolar(primerproceso)
	Logger.Info(fmt.Sprintf("Proceso inicial <%d> encolado en estado NEW", primerproceso.Pcb.Pid))

	// Avisar al planificador que hay un proceso esperando en NEW
	select {
	case NotificarLargoPlazo <- struct{}{}:
		Logger.Debug("Se informó al planificador que hay un proceso nuevo en NEW")
	default:
		// Si ya había un planificador bloqueado esperando, no hace falta hacer nada
		Logger.Debug("No se informó al planificador que hay un proceso nuevo en NEW ya que no era necesario")
	}
}
func CrearProceso(path string, tamanio int) *Proceso {
	proceso := &Proceso{
		Pcb:     CrearPCB(),
		Tamanio: tamanio,
		Path:    path,
	}
	return proceso
}
func GenerarPID() int {
	pidMutex.Lock()
	defer pidMutex.Unlock()
	nextPID++
	return nextPID
}
func CrearPCB() PCB {
	return PCB{
		Pid:        GenerarPID(),
		Pc:         0,
		Mtiempo:    [TOTAL_ESTADOS]int{},
		Mestado:    [TOTAL_ESTADOS]int{},
		Estimacion: globals.ClientConfig.InitialEstimate,
	}
}

// ---------------Canal de gestor de respuesta---------------
func NuevoGestorRespuestas() *GestorRespuestas {
	return &GestorRespuestas{
		canales: make(map[int]chan ResultadoCPU),
	}
}
func (gr *GestorRespuestas) Registrar(pid int) chan ResultadoCPU {
	gr.mu.Lock()
	defer gr.mu.Unlock()
	ch := make(chan ResultadoCPU)
	gr.canales[pid] = ch
	return ch
}
func (gr *GestorRespuestas) Obtener(pid int) (chan ResultadoCPU, bool) {
	gr.mu.Lock()
	defer gr.mu.Unlock()
	ch, ok := gr.canales[pid]
	return ch, ok
}
func (gr *GestorRespuestas) Eliminar(pid int) {
	gr.mu.Lock()
	defer gr.mu.Unlock()
	delete(gr.canales, pid)
}

// ---------------Planificadores de largo plazo---------------

func PlanificarLPConFIFO() {
	go func() {
		<-IniciarLargoPlazoChan
		Logger.Debug("Se inicializó Largo Plazo con FIFO")

		for {
			<-NotificarLargoPlazo

			if !ColasEstados[ESTADO_SUSP_READY].EstaVacia() {
				Logger.Debug("Se encontró proceso en SUSP. READY")
				proceso := ColasEstados[ESTADO_SUSP_READY].PrimeroCola()

				for {
					if InicializarProcesoMemoria(proceso) {
						Logger.Debug("Hay espacio en Memoria para el proceso, se procede a encolar en READY")

						duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
						ActualizarMetricas(&proceso.Pcb, ESTADO_SUSP_READY, int(duracion.Milliseconds()))

						ColasEstados[ESTADO_SUSP_READY].Desencolar()

						proceso.Pcb.TiempoEntradaEstado = time.Now()

						ColasEstados[ESTADO_READY].Encolar(proceso)

						Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa de SUSP_READY a READY", proceso.Pcb.Pid))

						select {
						case ReadyChan <- struct{}{}:
							Logger.Debug("Se informó que hay un proceso nuevo en READY")
						default:
							Logger.Warn("No se pudo enviar mensaje al canal: canal bloqueado o lleno")
						}
						break // Volvemos arriba
					} else {
						Logger.Debug(fmt.Sprintf("Memoria sin espacio para PID %d desde SUSP_READY. Esperando...", proceso.Pcb.Pid))
						<-NotificarLargoPlazo
					}
				}
			} else if !ColasEstados[ESTADO_NEW].EstaVacia() {
				Logger.Debug("Se encontró proceso en NEW")
				proceso := ColasEstados[ESTADO_NEW].PrimeroCola()

				for {
					if InicializarProcesoMemoria(proceso) {
						Logger.Debug("Hay espacio en Memoria para el proceso, se procede a encolar en READY")

						duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
						ActualizarMetricas(&proceso.Pcb, ESTADO_NEW, int(duracion.Milliseconds()))

						ColasEstados[ESTADO_NEW].Desencolar()

						proceso.Pcb.TiempoEntradaEstado = time.Now()

						ColasEstados[ESTADO_READY].Encolar(proceso)

						Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado NEW al estado READY", proceso.Pcb.Pid))

						select {
						case ReadyChan <- struct{}{}:
							Logger.Debug("Se informó que hay un proceso nuevo en READY")
						default:
							Logger.Warn("No se informó que hay un proceso nuevo en READY: canal bloqueado o lleno")
						}
						break //Volvemos arriba
					} else {
						Logger.Debug(fmt.Sprintf("Memoria sigue sin espacio para el proceso <%d>, se vuelve a esperar...", proceso.Pcb.Pid))
						<-NotificarLargoPlazo
					}
				}
			}
		}
	}()
}

func PlanificarLPConPMCP() {
	go func() {
		<-IniciarLargoPlazoChan

		for {
			select {
			case <-NotificarLargoPlazo:
				Logger.Debug("Se recibió notificación de proceso")

				// Intentar inicializar tantos procesos como sea posible
				for {
					// Siempre ordenamos antes de intentar
					ColasEstados[ESTADO_SUSP_READY].OrdenarPorTamanio()
					ColasEstados[ESTADO_NEW].OrdenarPorTamanio()

					// 1. Procesos en SUSP_READY tienen prioridad
					if !ColasEstados[ESTADO_SUSP_READY].EstaVacia() {
						Logger.Debug("Procesos en SUSP_READY")

						proceso := ColasEstados[ESTADO_SUSP_READY].Desencolar()
						duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
						ActualizarMetricas(&proceso.Pcb, ESTADO_SUSP_READY, int(duracion.Milliseconds()))

						if InicializarProcesoMemoria(proceso) {
							proceso.Pcb.TiempoEntradaEstado = time.Now()
							ColasEstados[ESTADO_READY].Encolar(proceso)

							Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado SUSP_READY al estado READY", proceso.Pcb.Pid))

							select {
							case ReadyChan <- struct{}{}:
								Logger.Debug("Se informó que hay un proceso nuevo en READY")
							default:
								Logger.Warn("No se informó que hay un proceso nuevo en READY: canal bloqueado o lleno")
							}

							continue // Intentar seguir inicializando más procesos
						}

						// No hubo memoria, reencolar
						Logger.Warn(fmt.Sprintf("No hay memoria para inicializar el proceso <PID:%d>, se reencola en SUSP_READY", proceso.Pcb.Pid))
						proceso.Pcb.TiempoEntradaEstado = time.Now()
						ColasEstados[ESTADO_SUSP_READY].Encolar(proceso)
						ColasEstados[ESTADO_SUSP_READY].OrdenarPorTamanio()
						<-NotificarLargoPlazo

					}

					// 2. Si no hay en SUSP_READY, intentamos con NEW
					if !ColasEstados[ESTADO_NEW].EstaVacia() {
						Logger.Debug("Procesos en NEW")

						proceso := ColasEstados[ESTADO_NEW].Desencolar()
						duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
						ActualizarMetricas(&proceso.Pcb, ESTADO_NEW, int(duracion.Milliseconds()))

						if InicializarProcesoMemoria(proceso) {
							proceso.Pcb.TiempoEntradaEstado = time.Now()
							ColasEstados[ESTADO_READY].Encolar(proceso)

							Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado NEW al estado READY", proceso.Pcb.Pid))

							select {
							case ReadyChan <- struct{}{}:
								Logger.Debug("Se informó que hay un proceso nuevo en READY")
							default:
								Logger.Warn("No se informó que hay un proceso nuevo en READY: canal bloqueado o lleno")
							}

							continue // Intentar seguir inicializando más procesos
						}

						// No hubo memoria, reencolar
						Logger.Warn(fmt.Sprintf("No hay memoria para inicializar el proceso <PID:%d>, se reencola en NEW", proceso.Pcb.Pid))
						proceso.Pcb.TiempoEntradaEstado = time.Now()
						ColasEstados[ESTADO_NEW].Encolar(proceso)
						ColasEstados[ESTADO_NEW].OrdenarPorTamanio()
						<-NotificarLargoPlazo
					}
					// Si no se pudo hacer nada más, salimos del bucle interno
					break
				}
			}
		}
	}()
}

// ---------------Planificadores de corto plazo---------------
func PlanificarCPConFIFO() {
	go func() {
		for {
			<-ReadyChan
			<-CpuLibreChan
			for {
				primerProceso := ColasEstados[ESTADO_READY].PrimeroCola()
				if primerProceso != nil {
					if HayCPULibre() {

						cpu := ObtenerCPULibre(primerProceso.Pcb.Pid)
						Logger.Debug(fmt.Sprintf("CPU %s asociada al proceso PID %d", cpu.ID, primerProceso.Pcb.Pid))

						duracion := time.Since(primerProceso.Pcb.TiempoEntradaEstado)
						ActualizarMetricas(&primerProceso.Pcb, ESTADO_READY, int(duracion.Milliseconds()))

						proceso := ColasEstados[ESTADO_READY].Desencolar()

						proceso.Pcb.TiempoEntradaEstado = time.Now()

						Logger.Debug(fmt.Sprintf("Creando canal para el proceso <PID:%d>", proceso.Pcb.Pid))
						canal := gestorRespuestas.Registrar(proceso.Pcb.Pid)
						Logger.Debug(fmt.Sprintf("Enviando a cpu <ID%s> proceso <PID%d>", cpu.ID, proceso.Pcb.Pid))

						EnviarADispatch(cpu, proceso.Pcb.Pid, proceso.Pcb.Pc)

						ColasEstados[ESTADO_EXECUTE].Encolar(proceso)
						Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado READY al estado EXECUTE", proceso.Pcb.Pid))
						Logger.Debug("Esperando confirmacion de CPU")

						resultado := <-canal

						Logger.Debug(fmt.Sprintf("Eliminando canal asociado a <PID%d>", proceso.Pcb.Pid))
						gestorRespuestas.Eliminar(proceso.Pcb.Pid)

						Logger.Debug(fmt.Sprintf("Actualizando PCB asociado a <PID:%d>", proceso.Pcb.Pid))
						proceso.Pcb.Pc = resultado.Pc
						proceso.Pcb.Motivo = resultado.Motivo
						ProcesarResultadoCPU(resultado)

					} else {
						Logger.Debug("No hay CPU libres, esperando...")
						<-CpuLibreChan
						continue
					}
				} else {
					Logger.Debug("No hay procesos en READY")
					break
				}
			}
		}
	}()
}
func PlanificarCPConSJF() {
	go func() {
		for {
			<-ReadyChan    // Espera a que haya al menos 1 proceso READY
			<-CpuLibreChan // Espera a que haya al menos 1 CPU libre

			for {
				// Busca el proceso con menor estimación en la cola READY
				proceso := ColasEstados[ESTADO_READY].DesencolarConMenorEstimacion()
				duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
				ActualizarMetricas(&proceso.Pcb, ESTADO_READY, int(duracion.Milliseconds()))
				if proceso == nil {
					Logger.Error("Error en el planificador de corto plazo")
				}
				cpu := ObtenerCPULibre(proceso.Pcb.Pid)
				Logger.Debug(fmt.Sprintf("CPU %s asociada al proceso PID %d", cpu.ID, proceso.Pcb.Pid))

				// Registramos un canal para esperar la devolución de CPU
				Logger.Debug(fmt.Sprintf("Creando canal para el proceso <PID:%d>", proceso.Pcb.Pid))
				canal := gestorRespuestas.Registrar(proceso.Pcb.Pid)

				// Lo mandamos a ejecutar
				Logger.Debug(fmt.Sprintf("Enviando a cpu <ID%s> proceso <PID%d>", cpu.ID, proceso.Pcb.Pid))
				EnviarADispatch(cpu, proceso.Pcb.Pid, proceso.Pcb.Pc)
				// Reiniciamos su tiempo de entrada, ahora para EXECUTE
				proceso.Pcb.TiempoEntradaEstado = time.Now()

				ColasEstados[ESTADO_EXECUTE].Encolar(proceso)
				Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado READY al estado EXECUTE", proceso.Pcb.Pid))

				// Espera bloqueante de la CPU
				Logger.Debug("Esperando confirmacion de CPU")
				resultado := <-canal

				Logger.Debug(fmt.Sprintf("Eliminando canal asociado a <PID%d>", proceso.Pcb.Pid))
				gestorRespuestas.Eliminar(proceso.Pcb.Pid)

				Logger.Debug(fmt.Sprintf("Actualizando PCB asociado a <PID:%d>", proceso.Pcb.Pid))
				proceso.Pcb.Pc = resultado.Pc
				proceso.Pcb.Motivo = resultado.Motivo
				Logger.Debug(fmt.Sprintf("PCB <PID%d> actualizado PC%d", proceso.Pcb.Pid, proceso.Pcb.Pc))

				if resultado.Motivo == "Interrupcion" {
					// Calcular nueva estimación de ráfaga
					R := time.Since(proceso.Pcb.TiempoEntradaEstado).Milliseconds()
					alpha := globals.ClientConfig.Alpha
					estAnterior := proceso.Pcb.Estimacion
					proceso.Pcb.Estimacion = float64(R)*alpha + (1-alpha)*estAnterior
					Logger.Debug(fmt.Sprintf("Estimacion anterior del proceso <PID> %d) -(<Estimacion Anterior> %f)", proceso.Pcb.Pid, estAnterior))
					Logger.Debug(fmt.Sprintf("Nueva estimacion del proceso (<PID> %d) -(<Estimacion> %f) ", proceso.Pcb.Pid, proceso.Pcb.Estimacion))
				}
				ProcesarResultadoCPU(resultado)
			}
		}
	}()
}
func PlanificarCPConSRT() {
	go func() {
		for {
			<-ReadyChan // Espera a que haya al menos un proceso READY

			for {
				proceso := ColasEstados[ESTADO_READY].DesencolarConMenorEstimacion()
				if proceso == nil {
					break
				}

				if HayCPULibre() {
					cpu := ObtenerCPULibre(proceso.Pcb.Pid)
					Logger.Debug(fmt.Sprintf("CPU %s asociada al proceso PID %d", cpu.ID, proceso.Pcb.Pid))
					duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
					ActualizarMetricas(&proceso.Pcb, ESTADO_READY, int(duracion.Milliseconds()))

					proceso.Pcb.TiempoEntradaEstado = time.Now()
					Logger.Debug(fmt.Sprintf("Creando canal para el proceso <PID:%d>", proceso.Pcb.Pid))
					canal := gestorRespuestas.Registrar(proceso.Pcb.Pid)

					Logger.Debug(fmt.Sprintf("Enviando a cpu <ID%s> proceso <PID%d>", cpu.ID, proceso.Pcb.Pid))
					EnviarADispatch(cpu, proceso.Pcb.Pid, proceso.Pcb.Pc)
					ColasEstados[ESTADO_EXECUTE].Encolar(proceso)
					Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado READY al estado EXECUTE", proceso.Pcb.Pid))

					go func(otroProceso *Proceso, ch chan PCB) {
						resultado := <-ch
						Logger.Debug(fmt.Sprintf("Eliminando canal asociado a <PID%d>", proceso.Pcb.Pid))
						gestorRespuestas.Eliminar(otroProceso.Pcb.Pid)

						Logger.Debug(fmt.Sprintf("Actualizando PCB asociado a <PID:%d>", proceso.Pcb.Pid))
						otroProceso.Pcb.Pc = resultado.Pc
						otroProceso.Pcb.Motivo = resultado.Motivo

						switch resultado.Motivo {
						case "Fin de proceso":
							ProcesarResultadoCPU(otroProceso)

						case "Interrupcion": // Por IO
							Logger.Debug(fmt.Sprintf("<PID%d> Desalojado por IO", otroProceso.Pcb.Pid))
							Logger.Debug(fmt.Sprintf("Estimacion anterior del proceso <PID> %d) -(<Estimacion Anterior> %f)", otroProceso.Pcb.Pid, otroProceso.Pcb.Estimacion))
							R := time.Since(otroProceso.Pcb.TiempoEntradaEstado).Milliseconds()
							alpha := globals.ClientConfig.Alpha
							otroProceso.Pcb.Estimacion = float64(R)*alpha + (1-alpha)*otroProceso.Pcb.Estimacion
							Logger.Debug(fmt.Sprintf("Nueva estimacion del proceso (<PID> %d) -(<Estimacion> %f) ", otroProceso.Pcb.Pid, otroProceso.Pcb.Estimacion))
							otroProceso.Pcb.TiempoEntradaEstado = time.Now()
							ColasEstados[ESTADO_READY].Encolar(otroProceso)
							Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado EXECUTE al estado READY", proceso.Pcb.Pid))

						case "Desalojo": // Por interrupción del sistema
							Logger.Debug(fmt.Sprintf("<PID%d> Desalojado por replanificacion", otroProceso.Pcb.Pid))
							Logger.Debug(fmt.Sprintf("Estimacion anterior del proceso <PID> %d) -(<Estimacion Anterior> %f)", otroProceso.Pcb.Pid, otroProceso.Pcb.Estimacion))
							R := time.Since(otroProceso.Pcb.TiempoEntradaEstado).Milliseconds()
							otroProceso.Pcb.Estimacion -= float64(R)
							otroProceso.Pcb.TiempoEntradaEstado = time.Now()
							Logger.Debug(fmt.Sprintf("Nueva estimacion del proceso (<PID> %d) -(<Estimacion> %f) ", otroProceso.Pcb.Pid, otroProceso.Pcb.Estimacion))
							ColasEstados[ESTADO_READY].Encolar(otroProceso)
							Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado EXECUTE al estado READY", proceso.Pcb.Pid))
						}
					}(proceso, canal)

				} else {
					// Evaluar si se debe desalojar algún proceso en ejecución
					procesoMasLento := ObtenerProcesoEnEjecucionConMayorEstimacion()
					if procesoMasLento != nil && proceso.Pcb.Estimacion < procesoMasLento.Pcb.Estimacion {

						// Reencolar el nuevo proceso para que vuelva a intentar
						proceso.Pcb.TiempoEntradaEstado = time.Now()
						ColasEstados[ESTADO_READY].Encolar(proceso)
					} else {
						// No hay desalojo, se reencola como cualquier otro
						proceso.Pcb.TiempoEntradaEstado = time.Now()
						ColasEstados[ESTADO_READY].Encolar(proceso)
					}
					break
				}
			}
		}
	}()
}
func ProcesarResultadoCPU(resultado ResultadoCPU) {

	switch resultado.Motivo {
	case "Fin de proceso":
		Logger.Debug("Se detectó motivo para PID %d: Fin de proceso", resultado.Pid)
		ColaExit.EncolarPID(resultado.Pid)
		Logger.Info(fmt.Sprintf("## (<PID>) - Solicitó syscall: <EXIT>"))
		EXIT()
		//Deberiamos infomar a CPU que se ejecuto la syscall o el proceso finalizo
	case "Interrupcion":
		Logger.Debug("Se detectó motivo para PID %d: Interrupcion", resultado.Pid)
		ColaIO.EncolarPID(resultado.Pid)
		IO(resultado.Argumento1, resultado.Argumento2)
	case "Dump memory":
		Logger.Debug("Se detecto motivo para PID%d: Dump memory", resultado.Pid)
		ColaDumpMemory.EncolarPID(resultado.Pid)
		DUMP_MEMORY()
		//Deberiamos infomar a CPU que se ejecuto la syscall o el proceso finalizo
	case "Iniciar proceso":
		Logger.Debug("Se detecto motivo para PID%d: Iniciar proceso", resultado.Pid)
		ColaInitProc.EncolarPID(resultado.Pid)
		INIT_PROC(resultado.Argumento1, resultado.Argumento2)
	case "Replanificacion":
		Logger.Debug("Se detectó motivo para PID %d: Replanificacion", resultado.Pid)
		// Implementar más adelante
	default:
		Logger.Warn("Motivo desconocido para PID %d: %s", resultado.Pid, resultado.Motivo)
	}
}

func MoverABlocked(proceso *Proceso) {
	pid := proceso.Pcb.Pid
	_ = ColasEstados[ESTADO_EXECUTE].BuscarYRemover(pid)
	// Actualizamos las métricas de EXECUTE
	duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
	ActualizarMetricas(&proceso.Pcb, ESTADO_EXECUTE, int(duracion.Milliseconds()))

	// Actualizamos su tiempo de entrada en BLOCKED
	proceso.Pcb.TiempoEntradaEstado = time.Now()

	// Encolar en BLOCKED
	ColasEstados[ESTADO_BLOCKED].Encolar(proceso)

	Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado EXECUTE al estado BLOCKED", proceso.Pcb.Pid))

	// Liberar CPU
	Logger.Debug(fmt.Sprintf("Liberando CPU asociada al proceso (<PID:%d>)", pid))
	LiberarCPUConPID(pid)

	// Disparar timer de posible suspensión
	select {
	case ProcesoABlocked <- pid:
		Logger.Debug("Se disparó timer de posible suspensión")
	default:
		Logger.Warn("No se disparó timer de posible suspensión")
	}
}

// ---------------Planificador de mediano plazo---------------

func PlanificarMedianoPlazo() {
	go func() {
		for {
			select {
			case pid := <-ProcesoABlocked:
				Logger.Debug(fmt.Sprintf("PID %d: Inicio timer por pasar a BLOCKED", pid))
				go IniciarTimerSuspension(pid)

			case pid := <-FinDeIO:
				Logger.Debug(fmt.Sprintf("PID %d: informó Fin de IO", pid))

				proceso := ColasEstados[ESTADO_BLOCKED].BuscarYRemover(pid)
				if proceso != nil {

					duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
					ActualizarMetricas(&proceso.Pcb, ESTADO_BLOCKED, int(duracion.Milliseconds()))
					proceso.Pcb.TiempoEntradaEstado = time.Now()
					Logger.Debug(fmt.Sprintf("PID %d: encontrado en BLOCKED", pid))

					ColasEstados[ESTADO_READY].Encolar(proceso)
					Logger.Info(fmt.Sprintf("## (<PID:%d>) finalizó IO y pasa a READY", pid))

					select {
					case ReadyChan <- struct{}{}:
						Logger.Debug("Se manda señal de que hay proceso en READY")
					default:
					}
				} else {
					// No está en BLOCKED, buscar en SUSP_BLOCKED
					Logger.Debug(fmt.Sprintf("PID %d: no encontrado en BLOCKED, buscando en SUSP_BLOCKED", pid))

					if NotificarMemoriaDesSuspender(pid) {
						proceso = ColasEstados[ESTADO_SUSP_BLOCKED].BuscarYRemover(pid)
						if proceso != nil {
							duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
							ActualizarMetricas(&proceso.Pcb, ESTADO_SUSP_BLOCKED, int(duracion.Milliseconds()))
							proceso.Pcb.TiempoEntradaEstado = time.Now()

							Logger.Debug(fmt.Sprintf("PID %d: encontrado en SUSP_BLOCKED", pid))
							ColasEstados[ESTADO_SUSP_READY].Encolar(proceso)
							Logger.Info(fmt.Sprintf("## (<PID:%d>) pasa de SUSP_BLOCKED a SUSP_READY (Fin de IO)", pid))
							NotificarLargoPlazo <- struct{}{}
						} else {
							Logger.Error(fmt.Sprintf("PID %d: no encontrado en SUSP_BLOCKED pese a des-suspensión aceptada", pid))
						}
					} else {
						Logger.Warn(fmt.Sprintf("PID %d: Memoria no autorizó des-suspender. Reintentará más tarde", pid))
						go func(pidReintentar int) {
							time.Sleep(100 * time.Millisecond)
							FinDeIO <- pidReintentar
						}(pid)
					}
				}
			}
		}
	}()
}

// ---------------Verificar tiempo suspendido---------------
func IniciarTimerSuspension(pid int) {
	tiempoMax := time.Duration(globals.ClientConfig.SuspensionTime) * time.Millisecond

	timer := time.NewTimer(tiempoMax)
	<-timer.C

	// Verificamos si sigue en BLOCKED
	proceso := ColasEstados[ESTADO_BLOCKED].BuscarYRemover(pid)
	if proceso != nil {
		duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
		ActualizarMetricas(&proceso.Pcb, ESTADO_BLOCKED, int(duracion.Milliseconds()))
		proceso.Pcb.TiempoEntradaEstado = time.Now()
		ColasEstados[ESTADO_SUSP_BLOCKED].Encolar(proceso)
		Logger.Info(fmt.Sprintf("## (<PID>) Pasa del estado <BLOCKED> al estado <SUSP_BLOCKED>"))

		// Avisamos a memoria que lo mande a swap
		NotificarMemoriaSuspender(proceso.Pcb.Pid)

		// Hay memoria disponible ahora
		select {
		case NotificarLargoPlazo <- struct{}{}:
			Logger.Debug("Hay mas espacio disponible")
		default:
		}
	} else {
		// No está en BLOCKED → ya terminó IO antes del timeout
		Logger.Debug(fmt.Sprintf("## (<PID:%d>) Timer cancelado, proceso ya no está en BLOCKED", pid))
	}
}

// ---------------Gestion de colas---------------
func (cola *ColaProcesos) Encolar(proceso *Proceso) { // Funcion de encolar con mutex incluido
	cola.mutex.Lock()
	defer cola.mutex.Unlock()
	proceso.Pcb.TiempoEntradaEstado = time.Now()
	cola.procesos = append(cola.procesos, proceso)
}

func (c *ColaPID) EncolarPID(pid int) {
	c.mutexColaPID.Lock()
	defer c.mutexColaPID.Unlock()
	c.pids = append(c.pids, pid)
	log.Printf("Se encoló PID %d\n", pid)
}

func (cola *ColaProcesos) BuscarYRemover(pid int) *Proceso { // Funcion para buscar un proceso en especifico segun PID y removerlo
	cola.mutex.Lock()
	defer cola.mutex.Unlock()
	for i, p := range cola.procesos {
		if p.Pcb.Pid == pid {
			// Eliminar proceso de la cola
			proceso := p
			cola.procesos = append(cola.procesos[:i], cola.procesos[i+1:]...)
			return proceso
		}
	}
	return nil
}

func (cola *ColaProcesos) Desencolar() *Proceso { // Funcion de desencolar con mutex incluido
	cola.mutex.Lock()
	defer cola.mutex.Unlock()
	if len(cola.procesos) == 0 {
		return nil
	}
	primero := cola.procesos[0]
	cola.procesos[0] = nil
	cola.procesos = cola.procesos[1:]
	return primero
}
func (c *ColaProcesos) OrdenarPorTamanio() {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	sort.Slice(c.procesos, func(i, j int) bool {
		return c.procesos[i].Tamanio < c.procesos[j].Tamanio
	})
}
func (cola *ColaProcesos) DesencolarMenorTamanio() *Proceso { // Funcion de desencolar segun menor tamaño (PMCP)
	cola.mutex.Lock()
	defer cola.mutex.Unlock()

	if len(cola.procesos) == 0 {
		return nil
	}
	// Buscar índice del proceso con menor tamaño y desencolarlo
	indiceMenor := 0
	for i, procesoMenor := range cola.procesos {
		if procesoMenor.Tamanio < cola.procesos[indiceMenor].Tamanio {
			indiceMenor = i
		}
	}
	proceso := cola.procesos[indiceMenor]
	cola.procesos = append(cola.procesos[:indiceMenor], cola.procesos[indiceMenor+1:]...)
	return proceso
}

func (c *ColaPID) DesencolarPID() int {
	c.mutexColaPID.Lock()
	defer c.mutexColaPID.Unlock()

	if len(c.pids) == 0 {
		return 0
	}
	pid := c.pids[0]
	c.pids = c.pids[1:]
	return pid
}

func (cola *ColaProcesos) ProcesoMenorTamanio() *Proceso {
	cola.mutex.Lock()
	defer cola.mutex.Unlock()

	if len(cola.procesos) == 0 {
		return nil
	}
	// Buscar índice del proceso con menor tamaño y desencolarlo
	indiceMenor := 0
	for i, procesoMenor := range cola.procesos {
		if procesoMenor.Tamanio < cola.procesos[indiceMenor].Tamanio {
			indiceMenor = i
		}
	}
	procesoMenor := cola.procesos[indiceMenor]
	return procesoMenor
}
func (cola *ColaProcesos) PrimeroCola() *Proceso { // Funcion para devolver el primer proceso en una cola
	cola.mutex.Lock()
	defer cola.mutex.Unlock()
	if len(cola.procesos) == 0 {
		return nil
	}
	return cola.procesos[0]
}
func (cola *ColaProcesos) EstaVacia() bool { // Funcion de verificar si la cola esta vacia con mutex incluido
	cola.mutex.Lock()
	defer cola.mutex.Unlock()
	return len(cola.procesos) == 0
}
func (cola *ColaProcesos) DesencolarConMenorEstimacion() *Proceso { //Función que recorre todos los procesos en READY y devuelve el de menor estimación
	cola.mutex.Lock()
	defer cola.mutex.Unlock()

	if len(cola.procesos) == 0 {
		return nil // No hay procesos en READY
	}
	// Inicializamos el índice con el primero como el "menor estimado"
	minIdx := 0
	for i := 1; i < len(cola.procesos); i++ {
		if cola.procesos[i].Pcb.Estimacion < cola.procesos[minIdx].Pcb.Estimacion {
			minIdx = i // Encontramos uno con menor estimación
		}
	}
	// Extraemos ese proceso
	proceso := cola.procesos[minIdx]
	// Lo sacamos de la cola.
	cola.procesos = append(cola.procesos[:minIdx], cola.procesos[minIdx+1:]...)
	return proceso
}
func ObtenerProcesoEnEjecucionConMayorEstimacion() *Proceso { // Esta función recorre todos los procesos en READY y devuelve el de menor estimación
	ColasEstados[ESTADO_EXECUTE].mutex.Lock()
	defer ColasEstados[ESTADO_EXECUTE].mutex.Unlock()

	if len(ColasEstados[ESTADO_EXECUTE].procesos) == 0 {
		return nil
	}

	max := ColasEstados[ESTADO_EXECUTE].procesos[0]
	for _, p := range ColasEstados[ESTADO_EXECUTE].procesos[1:] {
		if p.Pcb.Estimacion > max.Pcb.Estimacion {
			max = p
		}
	}
	return max
}

// ---------------Handler Memoria---------------
func InicializarProcesoMemoria(handshake *Proceso) bool {
	body, err := json.Marshal(handshake)
	if err != nil {
		log.Printf("error codificando handshake: %s", err.Error())
		return false
	}

	url := fmt.Sprintf("http://%s:%d/inicializar-proceso", globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		log.Printf("error enviando handshake a ip:%s puerto:%d -> %s", globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory, err.Error())
		return false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		Logger.Error(fmt.Sprintf("respuesta no exitosa del servidor: %s", resp.Status))
		return false
	}

	Logger.Debug(fmt.Sprintf("respuesta del servidor: %s", resp.Status))
	return true
}

func RealizarDumpMemory(pid int) bool {
	body, err := json.Marshal(pid)
	if err != nil {
		log.Printf("error codificando handshake: %s", err.Error())
		return false
	}

	url := fmt.Sprintf("http://%s:%d/realizar-dump", globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		log.Printf("Error enviando handshake a ip:%s puerto:%d -> %s", globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory, err.Error())
		return false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		Logger.Error(fmt.Sprintf("Respuesta no exitosa del servidor: %s", resp.Status))
		return false
	}

	Logger.Debug(fmt.Sprintf("Respuesta del servidor: %s", resp.Status))
	// Aca deberiamos poner una señal para el canal de Mediano plazo? Para que lo mueva a READY
	return true
}
func NotificarFinProcesoAMemoria(pid int) bool {
	body, _ := json.Marshal(map[string]int{
		"pid": pid,
	})
	url := fmt.Sprintf("http://%s:%d/finalizar-proceso", globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error(fmt.Sprintf("Error notificando a Memoria la finalización del PID %d: %s", pid, err))
		return false
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		Logger.Debug(fmt.Sprintf("Memoria confirmó liberación de PID %d", pid))
		return true
	}

	Logger.Debug(fmt.Sprintf("Memoria respondió con estado no exitoso para PID %d: %s", pid, resp.Status))
	return false
}
func NotificarMemoriaSuspender(pid int) {
	url := fmt.Sprintf("http://%s:%d/suspender-proceso", globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory)
	body := fmt.Sprintf(`{"pid": %d}`, pid)

	_, err := http.Post(url, "application/json", bytes.NewBuffer([]byte(body)))
	if err != nil {
		Logger.Error(fmt.Sprintf("Error notificando a memoria suspender", "pid", pid, "error", err))
	} else {
		Logger.Debug(fmt.Sprintf("Memoria notificada para suspender PID %d", pid))
	}
}
func NotificarMemoriaDesSuspender(pid int) bool {
	url := fmt.Sprintf("http://%s:%d/des-suspender-proceso", globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory)
	body := fmt.Sprintf(`{"pid": %d}`, pid)

	resp, err := http.Post(url, "application/json", bytes.NewBuffer([]byte(body)))
	if err != nil {
		Logger.Error(fmt.Sprintf("Error notificando a memoria des-suspender PID %d: %v", pid, err))
		return false
	}
	defer resp.Body.Close()

	// Leer respuesta del cuerpo
	resBody, err := io.ReadAll(resp.Body)
	if err != nil {
		Logger.Error(fmt.Sprintf("Error leyendo respuesta de memoria al des-suspender PID %d: %v", pid, err))
		return false
	}

	if resp.StatusCode == http.StatusOK {
		Logger.Debug(fmt.Sprintf("Memoria confirmó des-suspensión PID %d: %s", pid, string(resBody)))
		return true
	} else {
		Logger.Error(fmt.Sprintf("Memoria respondió error al des-suspender PID %d: %s", pid, string(resBody)))
		return false
	}
}

// ---------------IO---------------
func RegistrarModulo(nombre string, ip string, puerto int) {
	mutexIO.Lock()
	defer mutexIO.Unlock()

	modulosIO[nombre] = &DispositivoIO{
		Nombre:         nombre,
		IP:             ip,
		Puerto:         puerto,
		Ocupado:        false,
		ColaBloqueados: []*ProcesoIo{},
	}
	Motivo <- true
	IODisponible <- nombre
	Logger.Debug(fmt.Sprintf("Dispositivo IO registrado: %s (%s:%d)\n", nombre, ip, puerto))
}

// verifica si un módulo IO está registrado
func Existe(nombre string) bool {
	mutexIO.Lock()
	defer mutexIO.Unlock()
	_, ok := modulosIO[nombre]
	return ok
}

// devuelve el puntero al DispositivoIO correspondiente
func Obtener(nombre string) *DispositivoIO {
	mutexIO.Lock()
	defer mutexIO.Unlock()
	return modulosIO[nombre]
}

// marca el IO como ocupado
func Ocupar(nombre string) {
	mutexIO.Lock()
	defer mutexIO.Unlock()
	if io, ok := modulosIO[nombre]; ok {
		io.Ocupado = true
	}
}

// marca el IO como libre
func Liberar(nombre string) {
	mutexIO.Lock()
	defer mutexIO.Unlock()
	if io, ok := modulosIO[nombre]; ok {
		io.Ocupado = false
	}
}

func ObtenerSiguienteBloqueado(nombre string) *ProcesoIo {
	mutexIO.Lock()
	defer mutexIO.Unlock()
	if io, ok := modulosIO[nombre]; ok && len(io.ColaBloqueados) > 0 {
		proceso := io.ColaBloqueados[0]
		io.ColaBloqueados = io.ColaBloqueados[1:]
		return proceso
	}
	return nil
}
func AgregarABloqueados(procesoio *ProcesoIo) {
	mutexIO.Lock()
	defer mutexIO.Unlock()
	if io, ok := modulosIO[procesoio.NombreIO]; ok {
		io.ColaBloqueados = append(io.ColaBloqueados, procesoio)
	}
}

// ------------------HTTP IO------------------
func RecibirFinIO(w http.ResponseWriter, r *http.Request) bool {
	var data struct {
		Pid         int    `json:"pid"`
		Dispositivo string `json:"dispositivo"`
		FinIo       bool   `json:"finio"`
	}

	json.NewDecoder(r.Body).Decode(&data)

	Motivo <- data.FinIo
	IODisponible <- data.Dispositivo
	FinDeIO <- data.Pid

	// Notificar al planificador
	Logger.Debug(fmt.Sprintf("Desconexion de IO %d", data.Pid))

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
	return data.FinIo
}
func EnviarPeticionIO(ip string, puerto int, pid int, duracion int) {
	body, _ := json.Marshal(struct {
		Pid      int `json:"pid"`
		Duracion int `json:"duracion"`
	}{pid, duracion})

	url := fmt.Sprintf("http://%s:%d/solicitar_io", ip, puerto)
	_, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		slog.Error("Error solicitando IO", "pid", pid, "error", err.Error())

	}
}
func RecibirDesbloqueo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	var aviso AvisoFinIO
	err := json.NewDecoder(r.Body).Decode(&aviso)
	if err != nil {
		http.Error(w, "Error al decodificar aviso", http.StatusBadRequest)
		return
	}

	fmt.Printf("IO %s informó desbloqueo.\n", aviso.Nombre)
	Liberar(aviso.Nombre)

	// Desencolar y reenviar al siguiente
	siguienteProceso := ObtenerSiguienteBloqueado(aviso.Nombre)
	if siguienteProceso != nil {
		fmt.Printf("Reenviando proceso %d al IO %s.\n", siguienteProceso.PID, aviso.Nombre)
		Ocupar(aviso.Nombre)
		// Podrías almacenar duración por PID, aquí es hardcoded por simplicidad:
		EnviarPedidoIO(aviso.Nombre, siguienteProceso.PID, siguienteProceso.Duracion)
	}
}
func RecibirHandshakeIo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost { //verifico que sea un POST
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	var handshake HandshakeIo
	if err := json.NewDecoder(r.Body).Decode(&handshake); err != nil {
		log.Printf("Error al decodificar handshake: %s", err)
	}

	log.Printf("Dispositivo recibido:\nNombre: %s\nIP: %s\nPuerto: %d\n", handshake.Nombre, handshake.IP, handshake.Puerto)

	RegistrarModulo(handshake.Nombre, handshake.IP, handshake.Puerto)
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Handshake OK"))
}
func EnviarPedidoIO(nombre string, pid int, duracion int) {
	io := Obtener(nombre)
	if io == nil {
		fmt.Println("Error: módulo IO no encontrado")
		return
	}

	data := ProcesoIo{Pid: pid, Duracion: duracion}
	body, err := json.Marshal(data)
	if err != nil {
		fmt.Println("Error al serializar pedido IO:", err)
		return
	}

	url := fmt.Sprintf("http://%s:%d/io", io.IP, io.Puerto)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		fmt.Printf("Error al enviar al módulo IO (%s): %s\n", nombre, err)
		return
	}
	defer resp.Body.Close()

	fmt.Printf("Pedido IO enviado a %s: PID=%d, Duración=%dms\n", nombre, pid, duracion)
}

// ------------------HTTP CPU------------------
func RecibirHandshakeCPU(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	var handshake HandShakeCPU
	err := json.NewDecoder(r.Body).Decode(&handshake)
	if err != nil {
		http.Error(w, "Error al decodificar handshake", http.StatusBadRequest)
		fmt.Println("Error decodificando handshake CPU:", err)
		return
	}

	RegistrarCPU(handshake.Identificador, handshake.IP, handshake.Puerto)

	fmt.Printf("CPU conectada: %s (%s:%d)\n", handshake.Identificador, handshake.IP, handshake.Puerto)
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Handshake CPU recibido"))
}

func HandlerDeRespuestaCPU(w http.ResponseWriter, r *http.Request) {
	// Decodificar el cuerpo del request
	var resultado ResultadoCPU
	if err := json.NewDecoder(r.Body).Decode(&resultado); err != nil {
		http.Error(w, "Error al decodificar el resultado", http.StatusBadRequest)
		return
	}
	// Buscar el canal correspondiente al PID
	if canal, ok := gestorRespuestas.Obtener(resultado.Pid); ok {
		// Enviar el PCB al canal para desbloquear al planificador
		canal <- resultado
	} else {
		Logger.Error(fmt.Sprintf("No se encontró un canal registrado para el PID %d", resultado.Pid))
		http.Error(w, "PID no encontrado", http.StatusNotFound)
		return
	}

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok"))
}
func EnviarADispatch(cpu *CPU, pid int, pc int) {
	body, _ := json.Marshal(map[string]int{
		"pid": pid,
		"pc":  pc,
	})
	url := fmt.Sprintf("http://%s:%d/dispatch", cpu.IP, cpu.Puerto)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error(fmt.Sprintf("Error al enviar proceso a CPU %s: %s\n", cpu.ID, err))
		return
	}
	defer resp.Body.Close()
	Logger.Debug(fmt.Sprintf("Proceso %d enviado a CPU %s\n", pid, cpu.ID))
}

// ---------------Gestionar CPU---------------
func RegistrarCPU(id, ip string, puerto int) {
	cpuMutex.Lock()
	defer cpuMutex.Unlock()
	cpusConectadas[id] = &CPU{ID: id, IP: ip, Puerto: puerto, Ocupada: false, PIDActual: -1}
}
func HayCPULibre() bool {
	cpuMutex.Lock()
	defer cpuMutex.Unlock()
	for _, cpu := range cpusConectadas {
		if !cpu.Ocupada {
			return true
		}
	}
	return false
}
func ObtenerCPULibre(pid int) *CPU {
	cpuMutex.Lock()
	defer cpuMutex.Unlock()
	for _, cpu := range cpusConectadas {
		if !cpu.Ocupada {
			cpu.Ocupada = true
			cpu.PIDActual = pid
			return cpu
		}
	}
	return nil
}
func LiberarCPU(id string) {
	cpuMutex.Lock()
	defer cpuMutex.Unlock()
	if cpu, ok := cpusConectadas[id]; ok {
		cpu.Ocupada = false
		cpu.PIDActual = -1
	}
	// Avisamos que hay CPU libre
	select {
	case CpuLibreChan <- struct{}{}:
	default:
	}
}
func LiberarCPUConPID(pid int) {
	cpuMutex.Lock()
	defer cpuMutex.Unlock()
	for _, cpu := range cpusConectadas {
		if cpu.PIDActual == pid {
			cpu.Ocupada = false
			cpu.PIDActual = -1
			select {
			case CpuLibreChan <- struct{}{}:
			default:
			}
			return
		}
	}
}

// ---------------SYSCALLS---------------
func INIT_PROC(archivo_pseudocodigo string, tamanio int) {
	nuevoProceso := CrearProceso(archivo_pseudocodigo, tamanio)
	Logger.Info(fmt.Sprintf("## (<PID:%d>) Se crea el proceso - Estado: NEW", nuevoProceso.Pcb.Pid))

	if ColasEstados[ESTADO_NEW].EstaVacia() {
		ColasEstados[ESTADO_NEW].Encolar(nuevoProceso)
		for {
			// Preguntar para pasar a ready
			if InicializarProcesoMemoria(nuevoProceso) {
				Logger.Debug(fmt.Sprintf("Proceso <%d> aceptado por Memoria", nuevoProceso.Pcb.Pid))

				ColasEstados[ESTADO_NEW].Desencolar()
				duracion := time.Since(nuevoProceso.Pcb.TiempoEntradaEstado)
				ActualizarMetricas(&nuevoProceso.Pcb, ESTADO_NEW, int(duracion.Milliseconds()))

				ColasEstados[ESTADO_READY].Encolar(nuevoProceso)
				Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado NEW al estado READY", nuevoProceso.Pcb.Pid))
				// Avisamos que hay proceso listo
				select {
				case ReadyChan <- struct{}{}:
				default:
				}
				break

			} else {
				Logger.Debug("Memoria no tiene espacio para el proceso <%d>. Esperando liberación...", nuevoProceso.Pcb.Pid)
				<-NotificarLargoPlazo // Espera bloqueante
				log.Println("Señal recibida: Memoria liberó espacio.")
			}
		}
	} else {
		ColasEstados[ESTADO_NEW].mutex.Lock()
		ColasEstados[ESTADO_NEW].Encolar(nuevoProceso)
		select { // Avisar que hay un nuevo proceso en NEW para PMCP
		case NuevoProcesoEnNew <- struct{}{}:
		default:
		}
		ColasEstados[ESTADO_NEW].mutex.Unlock()
	}
}
func EXIT() {
	pid := ColaExit.DesencolarPID()
	ok := NotificarFinProcesoAMemoria(pid)
	if !ok {
		Logger.Error(fmt.Sprintf("Error: Memoria no confirmó la finalización del proceso PID %d. Abortando transición a EXIT.", pid))
		return
	}
	encontrado := false
	var cola int
	for i := 0; i < TOTAL_ESTADOS-1; i++ {
		for _, proceso := range ColasEstados[i].procesos {
			if proceso.Pcb.Pid == pid {
				encontrado = true
				cola = i
			}
		}
	}
	if !encontrado {
		Logger.Error("Proceso no encontrado en ninguna cola")
	}

	Logger.Info(fmt.Sprintf("## (<PID%d>) - Finaliza el proceso", pid))
	proceso := ColasEstados[cola].BuscarYRemover(pid)

	duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
	ActualizarMetricas(&proceso.Pcb, cola, int(duracion.Milliseconds()))

	ColasEstados[ESTADO_EXIT].Encolar(proceso)
	Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado EXECUTE al estado EXIT", pid))

	LoguearMetricas(&proceso.Pcb)

	Logger.Debug(fmt.Sprintf("Liberando CPU asociada al proceso (<PID:%d>)", pid))
	LiberarCPUConPID(pid)
	select {
	case NotificarLargoPlazo <- struct{}{}:
		Logger.Debug("Se notificó que hay memoria disponible")
	default:
		Logger.Debug("No se notificó que hay memoria disponible")
	}
}
func DUMP_MEMORY() {
	pid := ColaDumpMemory.DesencolarPID()
	proceso := ColasEstados[ESTADO_EXECUTE].BuscarYRemover(pid)
	duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
	ActualizarMetricas(&proceso.Pcb, ESTADO_EXECUTE, int(duracion.Milliseconds()))

	ColasEstados[ESTADO_BLOCKED].Encolar(proceso)
	Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado EXEC al estado BLOCKED", proceso.Pcb.Pid))
	select {
	case ProcesoABlocked <- proceso.Pcb.Pid:
		Logger.Debug("Se informo que hay un nuevo proceso bloqueado")
	default:
		Logger.Debug("No se informo que hay un nuevo proceso bloqueado")
	}
	if RealizarDumpMemory(pid) {
		ColasEstados[ESTADO_BLOCKED].BuscarYRemover(pid)
		ColasEstados[ESTADO_READY].Encolar(proceso)
		Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado BLOCKED al estado READY", proceso.Pcb.Pid))
	} else {
		ColaExit.EncolarPID(pid)
		EXIT()
		//Deberiamos infomar a CPU que se ejecuto el proceso finalizo
	}
}

func IO(nombreIO string, duracionMs int) {
	pid := ColaIO.DesencolarPID()
	if !Existe(nombreIO) {
		Logger.Error(fmt.Sprintf("IO %s no existe. Enviando proceso a EXIT.\n", nombreIO))
		ColaExit.EncolarPID(pid)
		EXIT()
		return
	}
	procesoIO := &ProcesoIo{
		NombreIO: nombreIO,
		Pid:      pid,
		Duracion: duracionMs,
	}

	proceso := ColasEstados[ESTADO_EXECUTE].BuscarYRemover(pid)
	duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
	ActualizarMetricas(&proceso.Pcb, ESTADO_EXECUTE, int(duracion.Milliseconds()))

	ColasEstados[ESTADO_BLOCKED].Encolar(proceso)
	Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado EXEC al estado BLOCKED", proceso.Pcb.Pid))
	select {
	case ProcesoABlocked <- proceso.Pcb.Pid:
		Logger.Debug("Se informo que hay un nuevo proceso bloqueado por IO")
	default:
		Logger.Debug("No se informo que hay un nuevo proceso bloqueado por IO")
	}

	io := Obtener(nombreIO)

	if io.Ocupado {
		Logger.Debug(fmt.Sprintf("IO %s ocupado. Bloqueando proceso en la cola de IO <%s>.\n", nombreIO))
		AgregarABloqueados(procesoIO)
	} else {
		Logger.Info(fmt.Sprintf("## (<PID%d>) - Bloqueado por IO: <%s>"), procesoIO.Pid, procesoIO.NombreIO)
		Ocupar(nombreIO)
		EnviarPeticionIO(io.IP, io.Puerto, procesoIO.Pid, procesoIO.Duracion)
	}

	go func() {
		for {
			Motivo := <-Motivo
			nombre := <-IODisponible
			if Motivo {
				// Desencolar y reenviar al siguiente
				siguienteProceso := ObtenerSiguienteBloqueado(nombre)
				if siguienteProceso != nil {
					EnviarPedidoIO(nombre, siguienteProceso.Pid, siguienteProceso.Duracion)
					Ocupar(nombre)
					Logger.Debug(fmt.Sprintf("Enviando proceso %d al IO %s.\n", procesoIO.Pid, nombre))
				}
			} else {
				for len(ColaBloqueados) > 0 {
					// Desencolás el primer proceso
					proceso := nombre.ColaBloqueados[0] //va el io no "nombre"
					nombre.ColaBloqueados = nombre.ColaBloqueados[1:]

					// Encolás su PID en otra cola
					ColaExit.EncolarPID(proceso.Pid)

					// Ejecutás EXIT
					EXIT()
				}

			}
		}
	}()

}

// ---------------METRICAS---------------
func ActualizarMetricas(pcbAActualizar *PCB, estado int, duracionMs int) {
	pcbAActualizar.Mtiempo[estado] += duracionMs
	pcbAActualizar.Mestado[estado]++
}

func LoguearMetricas(pcbALogear *PCB) {
	var nombresEstados = []string{

		"NEW", "READY", "EXECUTE", "BLOCKED", "SUSP_READY", "SUSP_BLOCKED",
	}
	Logger.Info(fmt.Sprintf("## (<PID %d>) - Métricas de estado:", pcbALogear.Pid))
	for i, nombre := range nombresEstados {
		Logger.Info(fmt.Sprintf("%s (%s_COUNT) %d (%s_TIME) %d ms",
			nombre,
			nombre,
			pcbALogear.Mestado[i],
			nombre,
			pcbALogear.Mtiempo[i],
		))
	}
}

// ---------------Conexiones HTTP---------------
func IniciarServidor() {

	globals.ClientConfig = &globals.Config{}
	err := connectionUtils.IniciarConfiguracion("configKernel/config.json", globals.ClientConfig)

	if err != nil {
		Logger.Error("No se pudo cargar la configuracion: " + err.Error())
		panic("Abortando por error de configuracion")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/handshake_cpu", RecibirHandshakeCPU)
	mux.HandleFunc("/devolucion_cpu", HandlerDeRespuestaCPU)
	mux.HandleFunc("/io/finalizado", RecibirFinIO)

	Logger.Debug("Kernel iniciado")

	go func() {
		if err :=
			http.ListenAndServe(":"+strconv.Itoa(globals.ClientConfig.PortKernel), mux); err != nil { // Funcion bloqueante, espera indefinidamente hasta que reciba un mensaje
			Logger.Error(fmt.Sprintf("Error al iniciar servidor HTTP: %s", err.Error()))
			panic("Abortando por error al inicializar servidor")
		}
	}()
	//EnviarMensajeMemoria()
	// err = http.ListenAndServe(":"+strconv.Itoa(globals.ClientConfig.PortKernel), mux) // Funcion bloqueante, espera indefinidamente hasta que reciba un mensaje
	// log.Fatalf("Error al iniciar servidor HTTP: %s", err.Error())

	if err != nil {
		Logger.Error("Error al conectarse con el servidor")
		panic("Abortando por falla al conectarse con el servidor")
	}

}
