package utils

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sisoputnfrba/tp-golang/kernel/globals"
	"github.com/sisoputnfrba/tp-golang/utils/colorLogs"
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
	TiempoEstado        float64
	TiempoEntradaEstado time.Time
	Motivo              string
	Estimacion          float64
	Syscall             bool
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
	Nombre    string
	IP        string
	PIDActual int
	Puerto    int
	Ocupado   bool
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
	Argumento1 string `json:"args1"`
	Argumento2 int    `json:"args2"`
	Syscall    bool   `json:"syscall"`
}
type MensajeIO struct {
	Pid         int    `json:"pid"`
	Dispositivo string `json:"nombre"`
	FinIo       bool   `json:"finalizo"`
	Puerto      int    `json:"puerto"`
}
type SolicitudIO struct {
	PID    int `json:"pid"`
	Tiempo int `json:"tiempo"`
}

// ---------------VARIABLES---------------
var (
	modulosIO = make(map[string][]*DispositivoIO)
	mutexIO   sync.Mutex
)
var (
	nextPID  = -1
	pidMutex sync.Mutex
)
var (
	cpusConectadas = make(map[string]*CPU)
	cpuMutex       sync.Mutex
)
var DesalojoMutex sync.Mutex
var PCBMutex sync.Mutex
var (
	CpuLibreChan = make(chan struct{}, 10) // Canal para avisar que hay CPU libre
	ReadyChan    = make(chan struct{}, 10) // Canal para avisar que hay proceso READY
)
var (
	ProcesoABlocked = make(chan int, 100) // PID de procesos que pasan a BLOCKED
	FinDeIO         = make(chan int)      // PID de procesos que finalizan IO
	IODisponible    = make(chan MensajeIO)
	NuevaIO         = make(chan MensajeIO)
)
var FinDump = make(chan int)

// Usamos un canal con buffer 1 para no bloquear al emisor si ya hay un aviso pendiente
var NuevoProcesoEnNew = make(chan struct{}, 5)
var IniciarLargoPlazoChan = make(chan struct{})
var ColasEstados = make(map[int]*ColaProcesos)
var NotificarLargoPlazo = make(chan struct{}, 10)
var gestorRespuestas = NuevoGestorRespuestas()
var ColaExit = ColaPID{}
var ColaDumpMemory = ColaPID{}
var ColaIO = ColaPID{}
var Logger *slog.Logger
var ColaBloqueados []*ProcesoIo
var mutexBloqueados sync.Mutex
var ContinuarDesalojo = make(chan struct{}, 100)

// ---------------Inicializar---------------

// Inicializa el logger global con consola + archivo
func ConfigurarLogger(nombreModulo string, nivel string) {
	logLevel := parsearNivel(nivel)

	// Crear carpeta de logs
	_ = os.MkdirAll("logs", os.ModePerm)

	// Abrir archivo de log
	archivo, err := os.OpenFile(fmt.Sprintf("logs/%s.log", nombreModulo), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0666)
	if err != nil {
		log.Fatalf("No se pudo abrir archivo de log: %v", err)
	}

	// Handler para archivo
	handlerArchivo := slog.NewTextHandler(archivo, &slog.HandlerOptions{
		Level: logLevel,
	})

	// Handler para consola con colores (usando ColorHandler que envuelve otro handler real)
	colorHandler := &colorLogs.ColorHandler{
		Handler: slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
			Level: logLevel,
		}),
	}

	// Handler combinado
	handler := &colorLogs.TeeHandler{
		Handlers: []slog.Handler{
			colorHandler,
			handlerArchivo,
		},
	}

	// Crear logger global
	Logger = slog.New(handler)
	Logger.Debug("Logger iniciado correctamente")
}

// Mapeo de string a slog.Level
func parsearNivel(n string) slog.Level {
	switch strings.ToUpper(n) {
	case "DEBUG":
		return slog.LevelDebug
	case "INFO":
		return slog.LevelInfo
	case "WARN":
		return slog.LevelWarn
	case "ERROR":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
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
	InitColas()
	ProcesoInicial()
	go func() {
		fmt.Print("Presione Enter\n") // No tenemos que loggear esto, sino que lo muestre por consola
		bufio.NewReader(os.Stdin).ReadBytes('\n')
		IniciarLargoPlazoChan <- struct{}{}
		Logger.Debug("Mensaje enviado (chan) para inicializar plan. largo plazo")
	}()
	ConfigKernel := globals.ClientConfig
	if ConfigKernel == nil {
		Logger.Error("Error al inicializar configuracion: configuracion no cargada")
		panic("Error fatal: configuracion no cargada")
	}

	switch ConfigKernel.ReadyIngressAlgorithm {
	case "FIFO":
		go PlanificarLPConFIFO()
	case "PMCP":
		go PlanificarLPConPMCP()
	default:
		Logger.Error(fmt.Sprintf("Algoritmo de planificacion no valido: %s", ConfigKernel.ReadyIngressAlgorithm))
		panic("Error fatal: algoritmo de planificacion invalido")
	}
}

func InicializarCortoPlazo() {
	ConfigKernel := globals.ClientConfig
	if ConfigKernel == nil {
		Logger.Error("Error al inicializar configuracion: configuracion no cargada")
		panic("Error fatal: configuracion no cargada")
	}

	switch ConfigKernel.SchedulerAlgorithm {
	case "FIFO":
		go PlanificarCPConFIFO()
	case "SJF":
		go PlanificarCPConSJF()
	case "SRT":
		go PlanificarCPConSRT()
	default:
		Logger.Error(fmt.Sprintf("Algoritmo de planificacion no valido: %s", ConfigKernel.ReadyIngressAlgorithm))
		panic("Error fatal: algoritmo de planificacion invalido")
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
		Logger.Error("Tamanio invalido: " + err.Error())
		os.Exit(1)
	}

	// Crear el proceso inicial (estructura PCB + metadatos)
	primerproceso := CrearProceso(archivo, tamanioarchivo)

	// Encolar directamente en NEW
	ColasEstados[ESTADO_NEW].Encolar(primerproceso)
	Logger.Info(fmt.Sprintf("Creacion de Proceso: ## (<PID%d>) Se crea el proceso - Estado: NEW", primerproceso.Pcb.Pid))

	// Avisar al planificador que hay un proceso esperando en NEW
	select {
	case NotificarLargoPlazo <- struct{}{}:
		Logger.Debug("Se informo al planificador que hay un proceso nuevo en NEW")
	default:
		//Logger.Warn("No se informo al planificador que hay un proceso nuevo en NEW ya que no era necesario")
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
		Pid:                 GenerarPID(),
		Pc:                  0,
		Mtiempo:             [TOTAL_ESTADOS]int{},
		Mestado:             [TOTAL_ESTADOS]int{},
		Estimacion:          globals.ClientConfig.InitialEstimate,
		TiempoEstado:        0,
		TiempoEntradaEstado: time.Time{},
		Motivo:              " ",
		Syscall:             false,
	}
}
func LiberarPCB(proceso *Proceso) {
	proceso.Pcb = PCB{} // resetea el contenido del PCB
}

// ---------------Canal de gestor de respuesta---------------
func NuevoGestorRespuestas() *GestorRespuestas {
	return &GestorRespuestas{
		canales: make(map[int]chan ResultadoCPU),
	}
}

// func (gr *GestorRespuestas) Registrar(pid int) chan ResultadoCPU {
// 	gr.mu.Lock()
// 	defer gr.mu.Unlock()
// 	ch := make(chan ResultadoCPU)
// 	gr.canales[pid] = ch
// 	return ch
// }

func (gr *GestorRespuestas) Registrar(pid int) chan ResultadoCPU {
	gr.mu.Lock()
	defer gr.mu.Unlock()

	if ch, ok := gr.canales[pid]; ok {
		return ch
	}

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
	if ch, ok := gr.canales[pid]; ok {
		close(ch) // Evitás fugas si alguien quedó esperando
		delete(gr.canales, pid)
	}
}

// ---------------Planificadores de largo plazo---------------

func PlanificarLPConFIFO() {
	go func() {
		<-IniciarLargoPlazoChan
		Logger.Debug("Se inicializo Largo Plazo con FIFO")
		for {
			<-NotificarLargoPlazo
			for {

				if !ColasEstados[ESTADO_SUSP_READY].EstaVacia() {
					Logger.Debug("Se encontro proceso en SUSP. READY")
					proceso := ColasEstados[ESTADO_SUSP_READY].PrimeroCola()
					for {
						if NotificarMemoriaDesSuspender(proceso.Pcb.Pid) {
							Logger.Debug("Proceso des-suspendido, se procede a encolar en READY")

							duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
							ActualizarMetricas(&proceso.Pcb, ESTADO_SUSP_READY, int(duracion.Milliseconds()))

							ColasEstados[ESTADO_SUSP_READY].Desencolar()

							ColasEstados[ESTADO_READY].Encolar(proceso)

							Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa de SUSP_READY a READY", proceso.Pcb.Pid))

							select {
							case ReadyChan <- struct{}{}:
								Logger.Debug("Se informo que hay un proceso nuevo en READY")
							default:
								//Logger.Warn("No se pudo enviar mensaje al canal: canal bloqueado o lleno")
							}
							break
						} else {
							Logger.Debug(fmt.Sprintf("Memoria sin espacio para des-suspender PID %d desde SUSP_READY. Esperando...", proceso.Pcb.Pid))
							break
						}
					}
				} else if !ColasEstados[ESTADO_NEW].EstaVacia() {
					Logger.Debug("Se encontro proceso en NEW")
					if !ColasEstados[ESTADO_SUSP_READY].EstaVacia() {
						Logger.Debug("Nuevo proceso apareció en SUSP_READY mientras evaluábamos NEW. Volvemos a priorizarlo.")
						continue
					}
					proceso := ColasEstados[ESTADO_NEW].PrimeroCola()

					for {
						if InicializarProcesoMemoria(proceso) {
							Logger.Debug("Hay espacio en Memoria para el proceso, se procede a encolar en READY")

							duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
							ActualizarMetricas(&proceso.Pcb, ESTADO_NEW, int(duracion.Milliseconds()))

							ColasEstados[ESTADO_NEW].Desencolar()

							ColasEstados[ESTADO_READY].Encolar(proceso)

							Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado NEW al estado READY", proceso.Pcb.Pid))

							select {
							case ReadyChan <- struct{}{}:
								Logger.Debug("Se informo que hay un proceso nuevo en READY, Desde el planificador de largo plazo")
							default:
								//Logger.Warn("No se informo que hay un proceso nuevo en READY: canal bloqueado o lleno")
							}
							break //Volvemos arriba
						} else {
							Logger.Debug(fmt.Sprintf("Memoria sigue sin espacio para el proceso <%d>, se vuelve a esperar...", proceso.Pcb.Pid))
							break
						}
					}
				}
				break
			}
		}
	}()
}

func PlanificarLPConPMCP() {
	go func() {
		<-IniciarLargoPlazoChan
		for {
			<-NotificarLargoPlazo
			Logger.Debug("Se recibio notificacion de memoria liberada o proceso nuevo en NEW")

			// Intentar inicializar tantos procesos como sea posible
			for {
				// 1. Procesos en SUSP_READY tienen prioridad
				if !ColasEstados[ESTADO_SUSP_READY].EstaVacia() {
					Logger.Debug("Hay procesos en SUSP_READY")

					proceso := ColasEstados[ESTADO_SUSP_READY].ProcesoMenorTamanio()

					if NotificarMemoriaDesSuspender(proceso.Pcb.Pid) {
						ColasEstados[ESTADO_SUSP_READY].BuscarYRemover(proceso.Pcb.Pid)
						duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
						ActualizarMetricas(&proceso.Pcb, ESTADO_SUSP_READY, int(duracion.Milliseconds()))
						Logger.Debug("Memoria autorizo a desuspender proceso")
						Logger.Info(fmt.Sprintf("Se desencola PID <%d> por tamanio <%d>", proceso.Pcb.Pid, proceso.Tamanio))

						ColasEstados[ESTADO_READY].Encolar(proceso)

						Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado <SUSP_READY> al estado <READY>", proceso.Pcb.Pid))

						select {
						case ReadyChan <- struct{}{}:
							Logger.Debug("Se informo que hay un proceso nuevo en READY")
						default:
							//Logger.Warn("No se informo que hay un proceso nuevo en READY: canal bloqueado o lleno")
						}

						break // Intentar seguir inicializando más procesos
					}
					// No hubo memoria
					Logger.Debug(fmt.Sprintf("Memoria sin espacio para des-suspender PID %d desde SUSP_READY. Esperando...", proceso.Pcb.Pid))

					break //vuelvo a esperar una señal en el canal

				}

				// 2. Si no hay en SUSP_READY, intentamos con NEW
				if !ColasEstados[ESTADO_NEW].EstaVacia() {
					Logger.Debug("Hay procesos en NEW")
					if !ColasEstados[ESTADO_SUSP_READY].EstaVacia() {
						Logger.Debug("Nuevo proceso apareció en SUSP_READY mientras evaluábamos NEW. Volvemos a priorizarlo.")
						continue
					}

					proceso := ColasEstados[ESTADO_NEW].ProcesoMenorTamanio()

					if InicializarProcesoMemoria(proceso) {
						Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado <NEW> al estado <READY>", proceso.Pcb.Pid))

						ColasEstados[ESTADO_NEW].BuscarYRemover(proceso.Pcb.Pid)
						duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
						ActualizarMetricas(&proceso.Pcb, ESTADO_NEW, int(duracion.Milliseconds()))

						ColasEstados[ESTADO_READY].Encolar(proceso)

						select {
						case ReadyChan <- struct{}{}:
							Logger.Debug("Se informo que hay un proceso nuevo en READY")
						default:
							//Logger.Warn("No se informo que hay un proceso nuevo en READY: canal bloqueado o lleno")
						}

						continue // Intentar seguir inicializando más procesos
					}

					// No hubo memoria, reencolar
					Logger.Warn(fmt.Sprintf("No hay memoria para inicializar el proceso <PID:%d>", proceso.Pcb.Pid))
					break
				}
				Logger.Debug("No hay procesos ni en SUSP_READY ni en NEW")
				break
			}
		}
	}()
}

// ---------------Planificadores de corto plazo---------------
func PlanificarCPConFIFO() {
	go func() {
		for {
			<-ReadyChan
			for {
				primerProceso := ColasEstados[ESTADO_READY].PrimeroCola()
				if primerProceso != nil {
					if HayCPULibre() {
						cpu := ObtenerCPULibre(primerProceso.Pcb.Pid)
						Logger.Info(fmt.Sprintf("CPU <%s> asociada al PID <%d>", cpu.ID, primerProceso.Pcb.Pid))

						duracion := time.Since(primerProceso.Pcb.TiempoEntradaEstado)
						ActualizarMetricas(&primerProceso.Pcb, ESTADO_READY, int(duracion.Milliseconds()))

						proceso := ColasEstados[ESTADO_READY].Desencolar()

						gestorRespuestas.Registrar(proceso.Pcb.Pid)

						EnviarADispatch(cpu, proceso.Pcb.Pid, proceso.Pcb.Pc)

						ColasEstados[ESTADO_EXECUTE].Encolar(proceso)
						Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado <READY> al estado <EXECUTE>", proceso.Pcb.Pid))
						Logger.Debug(fmt.Sprintf("Esperando confirmacion de CPU <%s> para el PID <%d> ", cpu.ID, proceso.Pcb.Pid))

						go func(proceso *Proceso, cpu *CPU) {
							for {

								resultado := <-gestorRespuestas.canales[proceso.Pcb.Pid]
								// Logger.Debug(fmt.Sprintf("Eliminando canal asociado a <PID%d>", proceso.Pcb.Pid))
								//gestorRespuestas.Eliminar(proceso.Pcb.Pid)

								proceso.Pcb.Pc = resultado.Pc
								proceso.Pcb.Motivo = resultado.Motivo
								ProcesarResultadoCPU(resultado)

							}
						}(proceso, cpu)

					} else {
						Logger.Debug("No hay CPU libres, esperando...")
						<-CpuLibreChan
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
			<-ReadyChan // Espera a que haya al menos 1 proceso READY
			Logger.Debug("ReadyChan habilitado")
			for {
				if !HayCPULibre() {
					Logger.Debug("No hay mas CPU libres, esperando...")
					<-CpuLibreChan
					// Logger.Debug("CpuLibreChan habilitado")

				}
				// Busca el proceso con menor estimación en la cola READY
				proceso := ColasEstados[ESTADO_READY].DesencolarConMenorEstimacion()
				if proceso == nil {
					Logger.Debug("No hay mas procesos en READY")
					break
				}
				Logger.Debug(fmt.Sprintf("Proceso encontrado en READY: %d", proceso.Pcb.Pid))

				duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
				ActualizarMetricas(&proceso.Pcb, ESTADO_READY, int(duracion.Milliseconds()))

				cpu := ObtenerCPULibre(proceso.Pcb.Pid)
				Logger.Debug(fmt.Sprintf("CPU %s asociada al proceso PID %d", cpu.ID, proceso.Pcb.Pid))

				// Registramos un canal para esperar la devolución de CPU
				Logger.Debug(fmt.Sprintf("Creando canal para el proceso <PID:%d>", proceso.Pcb.Pid))
				gestorRespuestas.Registrar(proceso.Pcb.Pid)

				// Lo mandamos a ejecutar
				Logger.Debug(fmt.Sprintf("Enviando a cpu <ID%s> proceso <PID%d>", cpu.ID, proceso.Pcb.Pid))
				EnviarADispatch(cpu, proceso.Pcb.Pid, proceso.Pcb.Pc)
				// Reiniciamos su tiempo de entrada, ahora para EXECUTE

				ColasEstados[ESTADO_EXECUTE].Encolar(proceso)
				Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado <READY> al estado <EXECUTE>", proceso.Pcb.Pid))

				// Espera bloqueante de la CPU
				Logger.Debug("Esperando confirmacion de CPU")

				go func(proceso *Proceso, cpu *CPU) {
					for {
						resultado := <-gestorRespuestas.canales[proceso.Pcb.Pid]

						// Logger.Debug(fmt.Sprintf("Eliminando canal asociado a <PID%d>", proceso.Pcb.Pid))
						// gestorRespuestas.Eliminar(proceso.Pcb.Pid)

						Logger.Debug(fmt.Sprintf("Actualizando PCB asociado a <PID:%d>", proceso.Pcb.Pid))
						proceso.Pcb.Pc = resultado.Pc
						proceso.Pcb.Motivo = resultado.Motivo
						Logger.Debug(fmt.Sprintf("Motivo: %s", resultado.Motivo))
						Logger.Debug(fmt.Sprintf("PCB <PID%d> actualizado PC%d", proceso.Pcb.Pid, proceso.Pcb.Pc))

						switch resultado.Motivo {
						case "Interrupcion":
							// Calcular nueva estimación de ráfaga

							R := time.Since(proceso.Pcb.TiempoEntradaEstado).Milliseconds()
							alpha := globals.ClientConfig.Alpha
							estAnterior := proceso.Pcb.Estimacion
							proceso.Pcb.Estimacion = float64(R)*alpha + (1-alpha)*estAnterior
							Logger.Info(fmt.Sprintf("Estimacion anterior del proceso <PID> %d) -(<Estimacion Anterior> %f)", proceso.Pcb.Pid, estAnterior))
							Logger.Info(fmt.Sprintf("Nueva estimacion del proceso (<PID> %d) -(<Estimacion> %f) ", proceso.Pcb.Pid, proceso.Pcb.Estimacion))
							ProcesarResultadoCPU(resultado)

						case "Dump Memory":

							R := time.Since(proceso.Pcb.TiempoEntradaEstado).Milliseconds()
							alpha := globals.ClientConfig.Alpha
							estAnterior := proceso.Pcb.Estimacion
							proceso.Pcb.Estimacion = float64(R)*alpha + (1-alpha)*estAnterior
							Logger.Info(fmt.Sprintf("Estimacion anterior del proceso <PID> %d) -(<Estimacion Anterior> %f)", proceso.Pcb.Pid, estAnterior))
							Logger.Info(fmt.Sprintf("Nueva estimacion del proceso (<PID> %d) -(<Estimacion> %f) ", proceso.Pcb.Pid, proceso.Pcb.Estimacion))
							ProcesarResultadoCPU(resultado)
						default:
							ProcesarResultadoCPU(resultado)
						}
					}
				}(proceso, cpu)
			}
		}
	}()
}

func PlanificarCPConSRT() {
	go func() {
		for {
			select {
			case <-ReadyChan:
				if HayCPULibre() {
					EnviarProcesoAEjecutar()
				} else {
					go EvaluarDesalojo()
				}
			case <-CpuLibreChan:
				if !ColasEstados[ESTADO_READY].EstaVacia() {
					ReadyChan <- struct{}{}
				}
			}
		}
	}()
}
func EnviarProcesoAEjecutar() {
	proceso := ColasEstados[ESTADO_READY].DesencolarConMenorEstimacion()
	if proceso == nil {
		return
	}
	duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
	ActualizarMetricas(&proceso.Pcb, ESTADO_READY, int(duracion.Milliseconds()))
	cpu := ObtenerCPULibre(proceso.Pcb.Pid)
	Logger.Debug(fmt.Sprintf("CPU <%s> asociada al proceso PID <%d>", cpu.ID, proceso.Pcb.Pid))
	gestorRespuestas.Registrar(proceso.Pcb.Pid)
	Logger.Debug(fmt.Sprintf("Creando canal para el proceso PID <%d>", proceso.Pcb.Pid))
	EnviarADispatch(cpu, proceso.Pcb.Pid, proceso.Pcb.Pc)
	go EsperarResultadoCPU(proceso)
	ColasEstados[ESTADO_EXECUTE].Encolar(proceso)
	//go EvaluarDesalojo()
	Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado <READY> al estado <EXECUTE>", proceso.Pcb.Pid))
}

func EsperarResultadoCPU(proceso *Proceso) {
	for {
		Logger.Debug(fmt.Sprintf("Esperando confirmacion de CPU para PID <%d>", proceso.Pcb.Pid))
		resultado := <-gestorRespuestas.canales[proceso.Pcb.Pid]
		Logger.Debug(fmt.Sprintf("Respuesta recibida para PID <%d>", resultado.Pid))
		//gestorRespuestas.Eliminar(resultado.Pid)
		//PCBMutex.Lock()
		proceso.Pcb.Pc = resultado.Pc
		proceso.Pcb.Motivo = resultado.Motivo
		proceso.Pcb.Syscall = resultado.Syscall
		//PCBMutex.Unlock()
		//Logger.Info(fmt.Sprintf("PID <%d> bandera <%t>", proceso.Pcb.Pid, proceso.Pcb.Syscall))

		switch resultado.Motivo {
		case "Interrupcion":
			proceso.Pcb.Syscall = false
			R := time.Since(proceso.Pcb.TiempoEntradaEstado).Milliseconds()
			alpha := globals.ClientConfig.Alpha
			estAnterior := proceso.Pcb.Estimacion
			proceso.Pcb.Estimacion = float64(R)*alpha + (1-alpha)*estAnterior
			Logger.Info(fmt.Sprintf("Estimacion anterior del proceso <PID> <%d> -(Estimacion Anterior) <%f>", proceso.Pcb.Pid, estAnterior))
			Logger.Info(fmt.Sprintf("Nueva estimacion del proceso por <IO> <PID> <%d>    -(Estimacion) <%f>", proceso.Pcb.Pid, proceso.Pcb.Estimacion))
			ProcesarResultadoCPU(resultado)
		case "Dump Memory":
			proceso.Pcb.Syscall = false
			R := time.Since(proceso.Pcb.TiempoEntradaEstado).Milliseconds()
			alpha := globals.ClientConfig.Alpha
			estAnterior := proceso.Pcb.Estimacion
			proceso.Pcb.Estimacion = float64(R)*alpha + (1-alpha)*estAnterior
			Logger.Info(fmt.Sprintf("Estimacion anterior del proceso <PID> <%d> -(Estimacion Anterior) <%f>", proceso.Pcb.Pid, estAnterior))
			Logger.Info(fmt.Sprintf("Nueva estimacion del proceso   <PID> <%d> -(Estimacion) <%f> ", proceso.Pcb.Pid, proceso.Pcb.Estimacion))
			ProcesarResultadoCPU(resultado)
		case "Replanificacion":
			R := time.Since(proceso.Pcb.TiempoEntradaEstado).Milliseconds()
			proceso.Pcb.Estimacion -= float64(R)
			Logger.Info(fmt.Sprintf("Nueva estimacion del proceso por <Replanificacion> <PID> <%d>   (Estimacion) <%f>", proceso.Pcb.Pid, proceso.Pcb.Estimacion))
			ProcesarResultadoCPU(resultado)
		default:
			ProcesarResultadoCPU(resultado)
		}
	}
}

// func EvaluarDesalojo() {
// 	Logger.Debug("Iniciando EvaluarDesalojo()")

// 	menorReady := ColasEstados[ESTADO_READY].ObtenerMenorEstimacion()
// 	mayorExec := ColasEstados[ESTADO_EXECUTE].ObtenerMayorEstimacion()

// 	if menorReady == nil || mayorExec == nil {
// 		Logger.Debug("No se puede evaluar desalojo: alguna de las colas esta vacia") // esta bien??
// 		return
// 	}

// 	if menorReady.Pcb.Estimacion < mayorExec.Pcb.Estimacion {

// 		CpuA := ObtenerCpuConPID(mayorExec.Pcb.Pid)

// 		if CpuA == nil {
// 			Logger.Error(fmt.Sprintf("No se encontró CPU ejecutando el proceso PID %d", mayorExec.Pcb.Pid)) // Esta bien??
// 			return
// 		}

// 		CheckInterrut(CpuA, mayorExec.Pcb.Pid)
// 		<-ContinuarDesalojo

// 		if !ColasEstados[ESTADO_EXECUTE].ExisteProceso(mayorExec.Pcb.Pid) {
// 			Logger.Warn(fmt.Sprintf("Proceso PID <%d> ya no está en EXECUTE. Cancelando desalojo", mayorExec.Pcb.Pid)) //Esta bien?
// 			return
// 		}

// 		Logger.Info(fmt.Sprintf("Desalojando PID <%d> <%f> con estimacion mas alta que  PID <%d> <%f> ", mayorExec.Pcb.Pid, mayorExec.Pcb.Estimacion, menorReady.Pcb.Pid, menorReady.Pcb.Estimacion))
// 		procesoADesalojar := ColasEstados[ESTADO_EXECUTE].BuscarYRemover(mayorExec.Pcb.Pid)
// 		if procesoADesalojar == nil {
// 			Logger.Warn(fmt.Sprintf("No se encontro al proceso PID: %d en EXECUTE", mayorExec.Pcb.Pid))
// 			return
// 			/*select {
// 			case ReadyChan <- struct{}{}:
// 				Logger.Debug("Se manda senial de que hay proceso en READY")
// 			default:
// 				Logger.Warn("No se mando senial de que hay proceso en READY")
// 			}
// 			*/
// 		}

// 		duracionE := time.Since(procesoADesalojar.Pcb.TiempoEntradaEstado)
// 		ActualizarMetricas(&procesoADesalojar.Pcb, ESTADO_EXECUTE, int(duracionE.Milliseconds()))
// 		ColasEstados[ESTADO_READY].Encolar(procesoADesalojar)

// 		procesoAEjecutar := ColasEstados[ESTADO_READY].BuscarYRemover(menorReady.Pcb.Pid)

// 		if procesoAEjecutar == nil {
// 			Logger.Error(fmt.Sprintf("No se encontró al proceso PID: %d en READY", menorReady.Pcb.Pid)) //Esta bien??
// 			return
// 		}

// 		duracionR := time.Since(procesoAEjecutar.Pcb.TiempoEntradaEstado)
// 		ActualizarMetricas(&procesoAEjecutar.Pcb, ESTADO_READY, int(duracionR.Milliseconds()))

// 		Logger.Info(fmt.Sprintf("## (<PID %d) - Desalojado por algoritmo SRT", procesoADesalojar.Pcb.Pid))
// 		Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado <EXECUTE> al estado <READY>", procesoADesalojar.Pcb.Pid))
// 		Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado <READY> al estado <EXECUTE>", procesoAEjecutar.Pcb.Pid))
// 		ColasEstados[ESTADO_EXECUTE].Encolar(procesoAEjecutar)

//			select {
//			case ReadyChan <- struct{}{}:
//				Logger.Debug("Se informo que hay un proceso nuevo en READY")
//			default:
//				Logger.Warn("No se informo que hay un proceso nuevo en READY: canal bloqueado o lleno")
//			}
//			Cpu := AsignarCPU(CpuA.ID, procesoAEjecutar.Pcb.Pid)
//			EnviarADispatch(Cpu, procesoAEjecutar.Pcb.Pid, procesoAEjecutar.Pcb.Pc)
//			Logger.Debug(fmt.Sprintf("PID <%d> mandado a la CPU <%s> por replanificacion de SRT", procesoAEjecutar.Pcb.Pid, Cpu.ID))
//			gestorRespuestas.Registrar(procesoAEjecutar.Pcb.Pid)
//			go EsperarResultadoCPU(procesoAEjecutar)
//		}
//	}

func EvaluarDesalojo() {
	Logger.Debug("Evaluando desalojo...")
	menorReady := ColasEstados[ESTADO_READY].ObtenerMenorEstimacion()
	mayorExec := ColasEstados[ESTADO_EXECUTE].ObtenerMayorEstimacion()

	if menorReady == nil || mayorExec == nil {
		Logger.Debug("No se puede evaluar desalojo: alguna de las colas esta vacia") // esta bien??
		return
	}
	if menorReady.Pcb.Estimacion < mayorExec.Pcb.Estimacion {
		Logger.Info(fmt.Sprintf("Intentando desalojar PID <%d> <%f> con estimacion mas alta que  PID <%d> <%f> ", mayorExec.Pcb.Pid, mayorExec.Pcb.Estimacion, menorReady.Pcb.Pid, menorReady.Pcb.Estimacion))
		CpuA := ObtenerCpuConPID(mayorExec.Pcb.Pid)
		CheckInterrut(CpuA, mayorExec.Pcb.Pid)

		// duracionE := time.Since(procesoADesalojar.Pcb.TiempoEntradaEstado)
		// ActualizarMetricas(&procesoADesalojar.Pcb, ESTADO_EXECUTE, int(duracionE.Milliseconds()))
		// ColasEstados[ESTADO_READY].Encolar(procesoADesalojar)

		// procesoAEjecutar := ColasEstados[ESTADO_READY].BuscarYRemover(menorReady.Pcb.Pid)

		// if procesoAEjecutar == nil {
		// 	Logger.Error(fmt.Sprintf("No se encontró al proceso PID: %d en READY", menorReady.Pcb.Pid)) //Esta bien??
		// 	return
		// }

		// duracionR := time.Since(procesoAEjecutar.Pcb.TiempoEntradaEstado)
		// ActualizarMetricas(&procesoAEjecutar.Pcb, ESTADO_READY, int(duracionR.Milliseconds()))

		// Logger.Info(fmt.Sprintf("## (<PID %d) - Desalojado por algoritmo SRT", procesoADesalojar.Pcb.Pid))
		// Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado <EXECUTE> al estado <READY>", procesoADesalojar.Pcb.Pid))
		// Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado <READY> al estado <EXECUTE>", procesoAEjecutar.Pcb.Pid))
		// //ColasEstados[ESTADO_EXECUTE].Encolar(procesoAEjecutar)

		// select {
		// case ReadyChan <- struct{}{}:
		// 	Logger.Debug("Se informo que hay un proceso nuevo en READY")
		// default:
		// 	Logger.Warn("No se informo que hay un proceso nuevo en READY: canal bloqueado o lleno")
		// }
		// Cpu := AsignarCPU(CpuA.ID, procesoAEjecutar.Pcb.Pid)
		// EnviarADispatch(Cpu, procesoAEjecutar.Pcb.Pid, procesoAEjecutar.Pcb.Pc)
		// Logger.Debug(fmt.Sprintf("PID <%d> mandado a la CPU <%s> por replanificacion de SRT", procesoAEjecutar.Pcb.Pid, Cpu.ID))
		// gestorRespuestas.Registrar(procesoAEjecutar.Pcb.Pid)
		// go EsperarResultadoCPU(procesoAEjecutar)
	}
}

func ProcesarResultadoCPU(resultado ResultadoCPU) {
	Cpu := ObtenerCpuConPID(resultado.Pid)
	switch resultado.Motivo {
	case "Fin de proceso":
		Logger.Info(fmt.Sprintf("## (<PID%d>) - Solicito syscall: <EXIT>", resultado.Pid))
		ColaExit.mutexColaPID.Lock()
		ColaExit.EncolarPID(resultado.Pid)
		ColaExit.mutexColaPID.Unlock()
		EXIT()
		EnviarAContinuarCPU(Cpu, resultado.Pid, true)
		if Cpu.Ocupada {
			Logger.Debug(fmt.Sprintf("Liberando CPU <%s> asociada al PID <%d>", Cpu.ID, resultado.Pid))
			LiberarCPUConPID(resultado.Pid)
		}
	case "Interrupcion":
		Logger.Info(fmt.Sprintf("## (<PID%d>) - Solicito syscall: <IO>", resultado.Pid))
		ColaIO.mutexColaPID.Lock()
		ColaIO.EncolarPID(resultado.Pid)
		ColaIO.mutexColaPID.Unlock()
		IO(resultado.Argumento1, resultado.Argumento2)
	case "Dump memory":
		Logger.Info(fmt.Sprintf("## (<PID%d>) - Solicito syscall: <DUMP_MEMORY>", resultado.Pid))
		ColaDumpMemory.mutexColaPID.Lock()
		ColaDumpMemory.EncolarPID(resultado.Pid)
		ColaDumpMemory.mutexColaPID.Unlock()
		DUMP_MEMORY()
	case "Iniciar proceso":
		Logger.Info(fmt.Sprintf("## (<PID%d>) - Solicito syscall: <INIT_PROC>", resultado.Pid))
		INIT_PROC(resultado.Argumento1, resultado.Argumento2)
		EnviarAContinuarCPU(Cpu, resultado.Pid, false)
	case "Replanificacion":
		proceso := ColasEstados[ESTADO_EXECUTE].BuscarYRemover(resultado.Pid)
		LiberarCPUConPID(resultado.Pid)
		duracionE := time.Since(proceso.Pcb.TiempoEntradaEstado)
		ActualizarMetricas(&proceso.Pcb, ESTADO_EXECUTE, int(duracionE.Milliseconds()))
		Logger.Info(fmt.Sprintf("## (<PID %d) - Desalojado por algoritmo SRT", proceso.Pcb.Pid))
		Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado <EXECUTE> al estado <READY>", proceso.Pcb.Pid))
		ColasEstados[ESTADO_READY].Encolar(proceso)
		select {
		case ReadyChan <- struct{}{}:
			Logger.Debug("Se manda senial de que hay proceso en READY")
		default:
			//Logger.Warn("No se mando senial de que hay proceso en READY")
		}
	default:
		Logger.Warn(fmt.Sprintf("Motivo desconocido para PID %d: %s", resultado.Pid, resultado.Motivo))
	}
}

// ---------------Planificador de mediano plazo---------------

func PlanificarMedianoPlazo() {
	for {
		select {
		case pid := <-ProcesoABlocked:
			Logger.Debug(fmt.Sprintf("PID <%d> Inicio timer por pasar a BLOCKED", pid))
			go IniciarTimerSuspension(pid)

		case pid := <-FinDeIO:
			Logger.Debug(fmt.Sprintf("PID <%d> informo Fin de IO", pid))

			proceso := ColasEstados[ESTADO_BLOCKED].BuscarYRemover(pid)
			if proceso != nil {
				duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
				ActualizarMetricas(&proceso.Pcb, ESTADO_BLOCKED, int(duracion.Milliseconds()))

				Logger.Debug(fmt.Sprintf("PID <%d> encontrado en BLOCKED", pid))

				ColasEstados[ESTADO_READY].Encolar(proceso)

				Logger.Info(fmt.Sprintf("## (<PID:%d>) finalizo IO y pasa a READY", pid))

				select {
				case ReadyChan <- struct{}{}:
					Logger.Debug("Se manda senial de que hay proceso en READY")
				default:
					//Logger.Warn("No se mando senial de que hay proceso en READY")
				}
			} else {
				// No está en BLOCKED, buscar en SUSP_BLOCKED
				Logger.Debug(fmt.Sprintf("PID <%d> no encontrado en BLOCKED, buscando en SUSP_BLOCKED", pid))

				proceso = ColasEstados[ESTADO_SUSP_BLOCKED].BuscarYRemover(pid)
				if proceso != nil {
					duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
					ActualizarMetricas(&proceso.Pcb, ESTADO_SUSP_BLOCKED, int(duracion.Milliseconds()))

					ColasEstados[ESTADO_SUSP_READY].Encolar(proceso)
					Logger.Info(fmt.Sprintf("## (<PID:%d>) pasa de SUSP_BLOCKED a SUSP_READY (Fin de IO)", pid))

					NotificarLargoPlazo <- struct{}{}
				} else {
					Logger.Error(fmt.Sprintf("PID %d: no encontrado ni en SUSP_BLOCKED ni en BLOCKED", pid))
				}
			}

		case pid := <-FinDump:

			Logger.Debug(fmt.Sprintf("PID <%d> informo Fin de DUMP", pid))
			proceso := ColasEstados[ESTADO_BLOCKED].BuscarYRemover(pid)
			if proceso == nil {
				return
			}
			duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
			ActualizarMetricas(&proceso.Pcb, ESTADO_BLOCKED, int(duracion.Milliseconds()))
			Logger.Debug(fmt.Sprintf("PID <%d> encontrado en BLOCKED", pid))

			ColasEstados[ESTADO_READY].Encolar(proceso)
			Logger.Info(fmt.Sprintf("## (<PID:%d>) pasa de BLOCKED a READY (Fin de DUMP)", proceso.Pcb.Pid))

			select {
			case ReadyChan <- struct{}{}:
				Logger.Debug("Se manda senial de que hay proceso en READY")
			default:
			}
		}
	}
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
		if NotificarMemoriaSuspender(proceso.Pcb.Pid) {
			ColasEstados[ESTADO_SUSP_BLOCKED].Encolar(proceso)
			Logger.Info(fmt.Sprintf("## (<PID%d>) Pasa del estado <BLOCKED> al estado <SUSP_BLOCKED>", proceso.Pcb.Pid))
		}

	} else {
		// No está en BLOCKED → ya terminó IO antes del timeout
		Logger.Debug(fmt.Sprintf("## (<PID:%d>) Timer cancelado, proceso ya no esta en BLOCKED", pid))
	}
}

// ---------------Gestion de colas---------------
func (cola *ColaProcesos) Encolar(proceso *Proceso) { // Funcion de encolar con mutex incluido
	cola.mutex.Lock()
	defer cola.mutex.Unlock()
	proceso.Pcb.TiempoEntradaEstado = time.Now()
	cola.procesos = append(cola.procesos, proceso)

	//LoguearProcesosEnColas()
}

func (c *ColaPID) EncolarPID(pid int) {
	c.pids = append(c.pids, pid)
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
	// Buscar índice del proceso con menor tamaño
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

	minIdx := 0

	if len(cola.procesos) != 1 {
		// Inicializamos el índice con el primero como el "menor estimado"
		for i := 1; i < len(cola.procesos); i++ {
			if cola.procesos[i].Pcb.Estimacion < cola.procesos[minIdx].Pcb.Estimacion {
				minIdx = i // Encontramos uno con menor estimación
			}
		}
	}
	// Extraemos ese proceso
	proceso := cola.procesos[minIdx]
	// Lo sacamos de la cola.
	cola.procesos = append(cola.procesos[:minIdx], cola.procesos[minIdx+1:]...)
	return proceso
}
func (cola *ColaProcesos) ObtenerMenorEstimacion() *Proceso {
	cola.mutex.Lock()
	defer cola.mutex.Unlock()

	if len(cola.procesos) == 0 {
		return nil
	}

	menor := cola.procesos[0]
	for _, p := range cola.procesos[1:] {
		if p.Pcb.Estimacion < menor.Pcb.Estimacion {
			menor = p
		}
	}
	return menor
}

func (cola *ColaProcesos) ObtenerMayorEstimacion() *Proceso {
	cola.mutex.Lock()
	defer cola.mutex.Unlock()

	if len(cola.procesos) == 0 {
		return nil
	}

	var mayor *Proceso
	var estimacionMax float64 = -1

	for _, p := range cola.procesos {
		tiempoEjecutado := time.Since(p.Pcb.TiempoEntradaEstado)
		estimacionRestante := p.Pcb.Estimacion - float64(tiempoEjecutado.Milliseconds())

		if estimacionRestante > estimacionMax {
			estimacionMax = estimacionRestante
			mayor = p
		}
	}
	return mayor
}

func (cola *ColaProcesos) ExisteProceso(pid int) bool {
	cola.mutex.Lock()
	defer cola.mutex.Unlock()
	for _, proceso := range cola.procesos {
		if proceso.Pcb.Pid == pid {
			return true
		}
	}
	return false
}

func LoguearProcesosEnColas() {
	nombresEstados := map[int]string{
		0: "NEW",
		1: "READY",
		2: "EXECUTE",
		3: "BLOCKED",
		4: "SUSP_READY",
		5: "SUSP_BLOCKED",
	}

	Logger.Info("----- Estado actual de las colas -----")

	for estado := 0; estado < TOTAL_ESTADOS-1; estado++ {
		cola := ColasEstados[estado]
		cola.mutex.Lock()
		var pids []int
		for _, proceso := range cola.procesos {

			pids = append(pids, proceso.Pcb.Pid)
		}
		cola.mutex.Unlock()

		nombre := nombresEstados[estado]
		if len(pids) == 0 {
			Logger.Info(fmt.Sprintf("[%s]: (vacia)", nombre))
		} else {
			Logger.Info(fmt.Sprintf("[%s]: %v", nombre, pids))
		}
	}

	Logger.Info("--------------------------------------")
}

// ---------------HTTP Memoria---------------
func InicializarProcesoMemoria(handshake *Proceso) bool {
	body, err := json.Marshal(handshake)
	if err != nil {
		Logger.Error(fmt.Sprintf("error codificando handshake: %s", err.Error()))
		return false
	}

	url := fmt.Sprintf("http://%s:%d/inicializar-proceso", globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error(fmt.Sprintf("error enviando handshake a ip:%s puerto:%d -> %s", globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory, err.Error()))
		return false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		Logger.Warn("Memoria no tiene los recursos suficientes para inicializar el proceso")
		return false
	}

	Logger.Debug(fmt.Sprintf("respuesta del servidor: %s", resp.Status))
	return true
}

func RealizarDumpMemory(pid int) bool {
	body, err := json.Marshal(pid)
	if err != nil {
		Logger.Error(fmt.Sprintf("error codificando handshake: %s", err.Error()))
		return false
	}

	url := fmt.Sprintf("http://%s:%d/realizar-dump", globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error(fmt.Sprintf("Error enviando handshake a ip:%s puerto:%d -> %s", globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory, err.Error()))
		return false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		Logger.Error(fmt.Sprintf("Respuesta no exitosa del servidor: %s", resp.Status))
		return false
	}

	Logger.Debug(fmt.Sprintf("Respuesta del servidor: %s", resp.Status))
	return true
}
func NotificarFinProcesoAMemoria(pid int) bool {
	body, _ := json.Marshal(map[string]int{
		"pid": pid,
	})
	url := fmt.Sprintf("http://%s:%d/finalizar-proceso", globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error(fmt.Sprintf("Error notificando a Memoria la finalizacion del PID %d: %s", pid, err))
		return false
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		Logger.Debug(fmt.Sprintf("Memoria confirmo liberacion de PID %d", pid))
		return true
	}

	Logger.Debug(fmt.Sprintf("Memoria respondio con estado no exitoso para PID %d: %s", pid, resp.Status))
	return false
}
func NotificarMemoriaSuspender(pid int) bool {
	url := fmt.Sprintf("http://%s:%d/suspender-proceso", globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory)
	body := fmt.Sprintf(`{"pid": %d}`, pid)

	resp, err := http.Post(url, "application/json", bytes.NewBuffer([]byte(body)))

	if err != nil {
		Logger.Error(fmt.Sprintf("Error notificando a memoria suspender pid%d", pid))
	} else {
		Logger.Debug(fmt.Sprintf("Memoria notificada para suspender PID %d", pid))
		if resp.StatusCode == http.StatusOK {
			//Logger.Debug(fmt.Sprintf("Memoria confirmo des-suspension PID <%d>  %s", pid, string(resBo)))
			select {
			case NotificarLargoPlazo <- struct{}{}:
				Logger.Debug("Se notifico que hay mas espacio disponible")
			default:
			}
			defer resp.Body.Close()
			return true
		}
	}
	return false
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
		Logger.Debug(fmt.Sprintf("Memoria confirmo des-suspension PID <%d>  %s", pid, string(resBody)))
		return true
	} else {
		Logger.Debug(fmt.Sprintf("Memoria respondio error al des-suspender PID <%d>: %s", pid, string(resBody)))
		return false
	}
}

// ---------------IO---------------
func RegistrarModulo(nombre string, ip string, puerto int) {
	nuevoDispositivo := &DispositivoIO{
		Nombre:    nombre,
		IP:        ip,
		Puerto:    puerto,
		Ocupado:   false,
		PIDActual: -1,
	}
	mutexIO.Lock()
	modulosIO[nombre] = append(modulosIO[nombre], nuevoDispositivo)
	mutexIO.Unlock()
	Logger.Debug(fmt.Sprintf("Dispositivo IO registrado  <%s> <(%s:%d)>", nombre, ip, puerto))
	go func() {
		Logger.Debug(fmt.Sprintf("Buscando proceso en espera de IO: <%s>", nombre))
		siguienteProceso := ObtenerSiguienteBloqueado(nombre)
		if siguienteProceso != nil {

			io := ObtenerDisponible(nombre)

			if io != nil {
				Logger.Debug(fmt.Sprintf("PID <%d> haciendo IO <%s> tras registrar nuevo dispositivo", siguienteProceso.Pid, nombre))
				Ocupar(nombre, siguienteProceso)
				Logger.Debug(fmt.Sprintf("Esperando respuesta de IO para PID <%d>", siguienteProceso.Pid))
				go ManejarRespuestaIO()
				EnviarPedidoIO(io, siguienteProceso.Pid, siguienteProceso.Duracion)
			}
		}
	}()
}

// verifica si un módulo IO está registrado
func Existe(nombre string) bool {
	mutexIO.Lock()
	defer mutexIO.Unlock()
	_, ok := modulosIO[nombre]
	return ok
}

// devuelve el puntero al DispositivoIO correspondiente
func ObtenerDisponible(nombre string) *DispositivoIO {
	mutexIO.Lock()
	defer mutexIO.Unlock()
	lista, ok := modulosIO[nombre]
	Logger.Debug(fmt.Sprintf("Dispositivos IO disponibles para <%s> %p", nombre, lista))
	if !ok {
		Logger.Warn(fmt.Sprintf("No se encontro modulo IO con nombre: %s", nombre))
		return nil
	}
	for _, dispositivo := range lista {
		if !dispositivo.Ocupado {
			return dispositivo
		}
	}
	Logger.Warn(fmt.Sprintf("No hay IO libres con nombre: %s", nombre))
	return nil // no hay disponibles
}

func ObtenerIOPorPID(pid int) *DispositivoIO {
	mutexIO.Lock()
	defer mutexIO.Unlock()

	for _, lista := range modulosIO {
		for _, io := range lista {
			if io.Ocupado && io.PIDActual == pid {
				Logger.Debug(fmt.Sprintf("Se encontro IO %s ocupado por PID <%d>", io.Nombre, pid))
				return io
			}
		}
	}
	Logger.Error(fmt.Sprintf("No se encontro ningun IO ocupado por PID <%d>", pid))
	return nil
}

// marca el IO como ocupado
func Ocupar(nombre string, proceso *ProcesoIo) {
	mutexIO.Lock()
	defer mutexIO.Unlock()
	dispositivos := modulosIO[nombre]
	for _, io := range dispositivos {
		if !io.Ocupado {
			io.Ocupado = true
			io.PIDActual = proceso.Pid
			Logger.Debug(fmt.Sprintf("Ocupando IO <%s> (IP <%s> : PUERTO <%d>)con PID <%d>", io.Nombre, io.IP, io.Puerto, io.PIDActual))
			break
		}
	}
}

// marca el IO como libre
func Liberar(pid int) {
	mutexIO.Lock()
	defer mutexIO.Unlock()
	for _, dispositivos := range modulosIO {
		for _, io := range dispositivos {
			if io.Ocupado && io.PIDActual == pid {
				io.Ocupado = false
				io.PIDActual = -1
				Logger.Debug(fmt.Sprintf("Liberando IO<%s> (IP <%s> : PUERTO <%d>)con PID <%d>", io.Nombre, io.IP, io.Puerto, pid))
				return
			}
		}
	}
	Logger.Error(fmt.Sprintf("No se encontro IO ocupado por PID <%d>", pid))
}

func ObtenerSiguienteBloqueado(nombre string) *ProcesoIo {
	mutexBloqueados.Lock()
	defer mutexBloqueados.Unlock()

	for i, proceso := range ColaBloqueados {
		if proceso.NombreIO == nombre {
			// Sacar de la cola
			ColaBloqueados = append(ColaBloqueados[:i], ColaBloqueados[i+1:]...)
			Logger.Debug(fmt.Sprintf("PID <%d> desbloqueado de la cola para IO <%s>", proceso.Pid, nombre))
			return proceso
		}
	}

	Logger.Debug(fmt.Sprintf("No hay procesos bloqueados para IO: %s", nombre))
	return nil
}

func AgregarABloqueados(proceso *ProcesoIo) {
	mutexBloqueados.Lock()
	defer mutexBloqueados.Unlock()
	ColaBloqueados = append(ColaBloqueados, proceso)
	Logger.Debug(fmt.Sprintf("PID <%d> agregado a la cola global de bloqueados IO <%s>", proceso.Pid, proceso.NombreIO))
}
func EliminarIOPorPID(pid int) {
	mutexIO.Lock()
	defer mutexIO.Unlock()
	for nombre, dispositivos := range modulosIO {
		for i, dispositivo := range dispositivos {
			if dispositivo.PIDActual == pid {
				Logger.Debug(fmt.Sprintf("Eliminando dispositivo IO '%s' (%s:%d) asociado a PID %d",
					dispositivo.Nombre, dispositivo.IP, dispositivo.Puerto, pid))

				// Eliminar el dispositivo del slice
				modulosIO[nombre] = append(dispositivos[:i], dispositivos[i+1:]...)

				// Si no queda ningún dispositivo bajo este nombre, eliminar la clave del map
				if len(modulosIO[nombre]) == 0 {
					delete(modulosIO, nombre)
				}
				return
			}
		}
		Logger.Error(fmt.Sprintf("No se encontro ningun dispositivo IO asociado al PID %d", pid))
	}
}
func EliminarIOPorPuerto(puerto int) {
	mutexIO.Lock()
	defer mutexIO.Unlock()
	for nombre, dispositivos := range modulosIO {
		for i, dispositivo := range dispositivos {
			if dispositivo.Puerto == puerto {
				Logger.Debug(fmt.Sprintf("Eliminando dispositivo IO '%s' con Puerto: %d",
					dispositivo.Nombre, dispositivo.Puerto))

				// Eliminar el dispositivo del slice
				modulosIO[nombre] = append(dispositivos[:i], dispositivos[i+1:]...)

				// Si no queda ningún dispositivo bajo este nombre, eliminar la clave del map
				if len(modulosIO[nombre]) == 0 {
					delete(modulosIO, nombre)
				}
				return
			}
		}
	}
	Logger.Error(fmt.Sprintf("No se encontro ningun dispositivo IO asociado al Puerto %d", puerto))
}
func ExisteDispositivo(nombre string) bool {
	mutexIO.Lock()
	defer mutexIO.Unlock()
	return len(modulosIO[nombre]) > 0
}

// ------------------HTTP IO------------------
func RespuestaIO(w http.ResponseWriter, r *http.Request) {
	var mensaje MensajeIO
	if err := json.NewDecoder(r.Body).Decode(&mensaje); err != nil {
		Logger.Error(fmt.Sprintf("Error al decodificar handshake: %s", err))
	}
	if mensaje.Pid == -1 {
		Logger.Debug("Desconexion de IO sin PID relacionado")
		EliminarIOPorPuerto(mensaje.Puerto)
		if !ExisteDispositivo(mensaje.Dispositivo) {
			for {
				proceso := ObtenerSiguienteBloqueado(mensaje.Dispositivo)
				if proceso == nil {
					break
				}
				Logger.Debug(fmt.Sprintf("(PID: %d) Pasa de <BLOCKED> a <EXIT> por desconexion de %s", proceso.Pid, mensaje.Dispositivo))
				ColaExit.mutexColaPID.Lock()
				ColaExit.EncolarPID(proceso.Pid)
				ColaExit.mutexColaPID.Unlock()
				EXIT()
			}
		}
	} else {
		IODisponible <- mensaje
		if mensaje.FinIo {
			FinDeIO <- mensaje.Pid
			//Logger.Debug(fmt.Sprintf("Notificando al planificador de mediano plazo por PID <%d>", mensaje.Pid))
		} else {
			Logger.Debug(fmt.Sprintf("Desconexion de IO relacionado al PID <%d>", mensaje.Pid))
		}
	}
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}
func RecibirHandshakeIo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost { //verifico que sea un POST
		http.Error(w, "Metodo no permitido", http.StatusMethodNotAllowed)
		return
	}

	var handshake HandshakeIo
	if err := json.NewDecoder(r.Body).Decode(&handshake); err != nil {
		Logger.Error(fmt.Sprintf("Error al decodificar handshake: %s", err))
	}

	Logger.Debug(fmt.Sprintf("Dispositivo recibido:\nNombre: %s\nIP: %s\nPuerto: %d", handshake.Nombre, handshake.IP, handshake.Puerto))
	RegistrarModulo(handshake.Nombre, handshake.IP, handshake.Puerto)
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Handshake OK"))
}
func EnviarPedidoIO(io *DispositivoIO, pid int, duracion int) {

	body, _ := json.Marshal(map[string]int{
		"pid":    pid,
		"tiempo": duracion,
	})
	time.Sleep(30 * time.Millisecond)
	url := fmt.Sprintf("http://%s:%d/solicitar-io", io.IP, io.Puerto)
	Logger.Debug(fmt.Sprintf("Pedido IO enviando a %s: PID=%d, Duracion=%dms", io.Nombre, pid, duracion))
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error(fmt.Sprintf("Error al enviar al modulo IO (%s): %s", io.Nombre, err))
		return
	}

	//Logger.Debug(fmt.Sprintf("Pedido IO enviado correctamente PID <%d>", pid))
	defer resp.Body.Close()
}

// ------------------HTTP CPU------------------
func RecibirHandshakeCPU(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Metodo no permitido", http.StatusMethodNotAllowed)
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

	if !ColasEstados[ESTADO_EXECUTE].ExisteProceso(resultado.Pid) {
		Logger.Warn(fmt.Sprintf("Proceso PID <%d> ya no está en EXECUTE. Cancelando desalojo", resultado.Pid)) //Esta bien?
		return
	}

	// Buscar el canal correspondiente al PID
	if canal, ok := gestorRespuestas.Obtener(resultado.Pid); ok {
		Logger.Debug(fmt.Sprintf("Notificando al canal <%p> que CPU envio un resultado ", canal))
		canal <- resultado
	} else {
		Logger.Error(fmt.Sprintf("No se encontro un canal registrado para el PID %d", resultado.Pid))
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
		Logger.Error(fmt.Sprintf("Error al enviar proceso a CPU %s: %s", cpu.ID, err))
		return
	}
	defer resp.Body.Close()
	Logger.Debug(fmt.Sprintf("Proceso %d enviado a CPU %s", pid, cpu.ID))
}

// func CheckInterrut(cpu *CPU, pid int) {
// 	body, _ := json.Marshal(map[string]int{
// 		"pid": pid,
// 	})
// 	url := fmt.Sprintf("http://%s:%d/check-interrupt", cpu.IP, cpu.Puerto)
// 	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
// 	if err != nil {
// 		Logger.Error(fmt.Sprintf("Error al interrupcion del proceso a CPU %s: %s", cpu.ID, err))
// 	}
// 	Logger.Debug(fmt.Sprintf("Interrupcion del proceso %d enviado a CPU %s", pid, cpu.ID))
// 	defer resp.Body.Close()

// }
func CheckInterrut(cpu *CPU, pid int) {
	body, _ := json.Marshal(map[string]int{
		"pid": pid,
	})
	url := fmt.Sprintf("http://%s:%d/check-interrupt", cpu.IP, cpu.Puerto)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error(fmt.Sprintf("Error al enviar interrupción al proceso PID <%d> en CPU %s: %s", pid, cpu.ID, err))
		return
	}

	// if resp.StatusCode != http.StatusOK {
	// 	Logger.Error(fmt.Sprintf("CPU %s respondió con status %d al intentar desalojar PID <%d>", cpu.ID, resp.StatusCode, pid))
	// 	return
	// }

	Logger.Debug("Interrupcion")
	defer resp.Body.Close()
}

func EnviarAContinuarCPU(cpu *CPU, pid int, findeproceso bool) {
	var data struct {
		PID          int  `json:"pid"`
		FinDeProceso bool `json:"findeproceso"`
	}

	data.PID = pid
	data.FinDeProceso = findeproceso

	body, err := json.Marshal(data)
	if err != nil {
		Logger.Error(fmt.Sprintf("Error al serializar JSON: %s", err))
		return
	}

	url := fmt.Sprintf("http://%s:%d/continuar", cpu.IP, cpu.Puerto)
	//Logger.Debug(fmt.Sprintf("Valor terminado en kernel: %v", data.FinDeProceso))

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error(fmt.Sprintf("Error al enviar confirmacion a CPU %s: %s", cpu.ID, err))
		return
	}
	defer resp.Body.Close()

	Logger.Debug(fmt.Sprintf("Enviando confirmacion exitosa de motivo: < > del PID%d a CPU %s", pid, cpu.ID))
}

// ---------------CPU---------------
func RegistrarCPU(id string, ip string, puerto int) {
	cpuMutex.Lock()
	defer cpuMutex.Unlock()
	cpusConectadas[id] = &CPU{ID: id, IP: ip, Puerto: puerto, Ocupada: false, PIDActual: -1}
	select {
	case CpuLibreChan <- struct{}{}:
	default:
	}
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
	Logger.Debug(fmt.Sprintf("No se encontro CPU asociada al proceso PID <%d>", pid))
}

func ObtenerCpuConPID(pid int) *CPU {
	cpuMutex.Lock()
	defer cpuMutex.Unlock()
	for _, cpu := range cpusConectadas {
		if cpu.PIDActual == pid {
			return cpu
		}
	}
	return nil
}

func AsignarCPU(id string, pid int) *CPU {
	cpuMutex.Lock()
	defer cpuMutex.Unlock()
	for _, cpu := range cpusConectadas {
		if cpu.ID == id {
			cpu.PIDActual = pid
			cpu.Ocupada = true
			return cpu
		}
	}
	return nil
}

// ---------------SYSCALLS---------------
func INIT_PROC(archivo_pseudocodigo string, tamanio int) {
	nuevoProceso := CrearProceso(archivo_pseudocodigo, tamanio)
	Logger.Info(fmt.Sprintf("## (<PID:%d>) Se crea el proceso - Estado <NEW>", nuevoProceso.Pcb.Pid))

	ColasEstados[ESTADO_NEW].Encolar(nuevoProceso)

	// Notificar al planificador de largo plazo
	select {
	case NotificarLargoPlazo <- struct{}{}:
		//Logger.Debug("INIT_PROC notifico al planificador de largo plazo")
	default:
		//Logger.Warn("No se pudo notificar al planificador de largo plazo: canal lleno o bloqueado")
	}
}
func EXIT() {
	ColaExit.mutexColaPID.Lock()
	pid := ColaExit.DesencolarPID()
	defer ColaExit.mutexColaPID.Unlock()

	ok := NotificarFinProcesoAMemoria(pid)
	if !ok {
		Logger.Error(fmt.Sprintf("Error: Memoria no confirmo la finalizacion del proceso PID %d. Abortando transicion a EXIT.", pid))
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

	Logger.Info(fmt.Sprintf("## (<PID:%d>) - Finaliza el proceso", pid))
	proceso := ColasEstados[cola].BuscarYRemover(pid)

	duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
	ActualizarMetricas(&proceso.Pcb, cola, int(duracion.Milliseconds()))

	ColasEstados[ESTADO_EXIT].Encolar(proceso)
	Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado <EXECUTE> al estado <EXIT>", pid))
	LoguearProcesosEnColas()

	LoguearMetricas(&proceso.Pcb)
	LiberarPCB(proceso)
	select {
	case NotificarLargoPlazo <- struct{}{}:
		//Logger.Debug("Se notifico que hay memoria disponible")
	default:
		Logger.Debug("No se notifico que hay memoria disponible")
	}

	Logger.Debug("Final de la funcion EXIT")
}
func DUMP_MEMORY() {

	ColaDumpMemory.mutexColaPID.Lock()
	pid := ColaDumpMemory.DesencolarPID()
	ColaDumpMemory.mutexColaPID.Unlock()
	LiberarCPUConPID(pid)
	select {
	case CpuLibreChan <- struct{}{}:
		Logger.Debug("Se informo que hay una CPU libre por proceso bloqueado por DUMP MEMORY")
	default:
		Logger.Debug("No se informo que hay una CPU libre por proceso bloqueado por DUMP MEMORY")
	}
	proceso := ColasEstados[ESTADO_EXECUTE].BuscarYRemover(pid)
	// proceso.Pcb.Syscall = false
	// Logger.Info(fmt.Sprintf("PID <%d> bandera <%t>", proceso.Pcb.Pid, proceso.Pcb.Syscall))
	duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
	ActualizarMetricas(&proceso.Pcb, ESTADO_EXECUTE, int(duracion.Milliseconds()))

	ColasEstados[ESTADO_BLOCKED].Encolar(proceso)
	Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado <EXECUTE> al estado <BLOCKED>", proceso.Pcb.Pid))
	select {
	case ProcesoABlocked <- proceso.Pcb.Pid:
		Logger.Debug("Se informo que hay un nuevo proceso bloqueado")
	default:
		Logger.Debug("No se informo que hay un nuevo proceso bloqueado")
	}

	if RealizarDumpMemory(pid) {
		FinDump <- pid
	} else {
		ColaExit.mutexColaPID.Lock()
		ColaExit.EncolarPID(pid)
		ColaExit.mutexColaPID.Unlock()
		EXIT()
	}
}

func IO(nombreIO string, duracionMs int) {
	ColaIO.mutexColaPID.Lock()
	pid := ColaIO.DesencolarPID()
	ColaIO.mutexColaPID.Unlock()

	Logger.Debug(fmt.Sprintf("Entrando a IO con nombre <%s> y duración <%d>", nombreIO, duracionMs))
	Logger.Debug(fmt.Sprintf("Liberando CPU asociada al proceso PID <%d>", pid))
	LiberarCPUConPID(pid)
	if !ValidarDispositivoIO(nombreIO, pid) {
		return
	}

	proceso := ColasEstados[ESTADO_EXECUTE].BuscarYRemover(pid)
	// proceso.Pcb.Syscall = false
	// Logger.Info(fmt.Sprintf("PID <%d> bandera <%t>", proceso.Pcb.Pid, proceso.Pcb.Syscall))
	duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
	ActualizarMetricas(&proceso.Pcb, ESTADO_EXECUTE, int(duracion.Milliseconds()))

	ColasEstados[ESTADO_BLOCKED].Encolar(proceso)

	Logger.Info(fmt.Sprintf("## (<PID:%d>) Pasa del estado <EXECUTE> al estado <BLOCKED>", proceso.Pcb.Pid))

	select {
	case ProcesoABlocked <- proceso.Pcb.Pid:
		//Logger.Debug("Se informo que hay un nuevo proceso bloqueado por IO")
	default:
		Logger.Debug("No se informo que hay un nuevo proceso bloqueado por IO")
	}

	Logger.Info(fmt.Sprintf("## (<PID %d>) - Bloqueado por IO: <%s>", pid, nombreIO))
	// Crear un nuevo proceso IO
	procesoIO := &ProcesoIo{
		NombreIO: nombreIO,
		Pid:      pid,
		Duracion: duracionMs,
	}

	io := ObtenerDisponible(nombreIO)

	if io != nil {
		Logger.Debug(fmt.Sprintf("PID <%d> haciendo IO <%s>", pid, nombreIO))
		Ocupar(nombreIO, procesoIO)
		Logger.Debug(fmt.Sprintf("Esperando respuesta de IO para PID <%d>", procesoIO.Pid))
		go ManejarRespuestaIO()
		EnviarPedidoIO(io, procesoIO.Pid, procesoIO.Duracion)
	} else {
		Logger.Debug(fmt.Sprintf("IO <%s> ocupado. Bloqueando proceso en la cola de IO <%s>.", nombreIO, nombreIO))
		AgregarABloqueados(procesoIO)
	}
	//go nuevoIO()

}

// func nuevoIO() {
// 	for {
// 		mensaje := <-NuevaIO
// 		siguienteProceso := ObtenerSiguienteBloqueado(mensaje.Dispositivo)
// 		if siguienteProceso != nil {
// 			io := ObtenerDisponible(mensaje.Dispositivo)
// 			Logger.Debug(fmt.Sprintf("PID <%d> haciendo IO <%s>", siguienteProceso.Pid, mensaje.Dispositivo))
// 			Ocupar(mensaje.Dispositivo, siguienteProceso)
// 			Logger.Debug(fmt.Sprintf("Esperando respuesta de IO para PID <%d>", siguienteProceso.Pid))
// 			go ManejarRespuestaIO()
// 			EnviarPedidoIO(io, siguienteProceso.Pid, siguienteProceso.Duracion)
// 		}
// 	}
// }

func ValidarDispositivoIO(nombreIO string, pid int) bool {
	if !Existe(nombreIO) {
		Logger.Error(fmt.Sprintf("IO <%s> no existe. Enviando proceso a <EXIT>.", nombreIO))
		ColaExit.mutexColaPID.Lock()
		ColaExit.EncolarPID(pid)
		ColaExit.mutexColaPID.Unlock()
		EXIT()
		return false
	}
	return true
}

func ManejarRespuestaIO() {
	for {
		mensaje, ok := <-IODisponible

		if !ok {
			Logger.Debug("Canal IO Disponible cerrado, finalizando handler")
			return
		}

		Logger.Debug(fmt.Sprintf("(<PID: %d>) Mensaje de IO Finalizado: %t", mensaje.Pid, mensaje.FinIo))
		if mensaje.FinIo {
			Liberar(mensaje.Pid)
			siguienteProceso := ObtenerSiguienteBloqueado(mensaje.Dispositivo)
			if siguienteProceso != nil {
				io := ObtenerDisponible(mensaje.Dispositivo)
				Logger.Debug(fmt.Sprintf("PID <%d> haciendo IO <%s>", siguienteProceso.Pid, mensaje.Dispositivo))
				Ocupar(mensaje.Dispositivo, siguienteProceso)
				Logger.Debug(fmt.Sprintf("Esperando respuesta de IO para PID <%d>", siguienteProceso.Pid))
				go ManejarRespuestaIO()
				EnviarPedidoIO(io, siguienteProceso.Pid, siguienteProceso.Duracion)

			} else {
				Logger.Debug(fmt.Sprintf("No hay mas procesos esperando a IO %s.", mensaje.Dispositivo))
			}

		} else {
			dispositivo := ObtenerIOPorPID(mensaje.Pid)
			EliminarIOPorPID(dispositivo.PIDActual)

			ColaExit.mutexColaPID.Lock()
			ColaExit.EncolarPID(dispositivo.PIDActual)
			ColaExit.mutexColaPID.Unlock()
			EXIT()
			if !ExisteDispositivo(dispositivo.Nombre) {
				for {

					proceso := ObtenerSiguienteBloqueado(dispositivo.Nombre)
					if proceso == nil {
						break
					}

					Logger.Debug(fmt.Sprintf("(PID: %d) Pasa de <BLOCKED> a <EXIT> por desconexion de %s", proceso.Pid, dispositivo.Nombre))
					ColaExit.mutexColaPID.Lock()
					ColaExit.EncolarPID(proceso.Pid)
					ColaExit.mutexColaPID.Unlock()
					EXIT()
				}
			}
		}
	}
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
	Logger.Info(fmt.Sprintf("## (<PID:%d>) - Metricas de estado:", pcbALogear.Pid))
	for i, nombre := range nombresEstados {
		Logger.Info(fmt.Sprintf("(ESTADO_%s) (COUNT) <%d> (TIME) <%d> ms",
			nombre,
			pcbALogear.Mestado[i],
			pcbALogear.Mtiempo[i],
		))
	}
	Logger.Info(fmt.Sprintf("PID <%d> Tiempo de espera promedio <%d>", pcbALogear.Pid, pcbALogear.Mtiempo[ESTADO_READY]/pcbALogear.Mestado[ESTADO_READY]))
}

// ---------------Conexiones HTTP---------------
func IniciarServidor(nombreConfig string) {

	globals.ClientConfig = &globals.Config{}
	err := IniciarConfiguracion(nombreConfig)

	if err != nil {
		log.Fatalf("No se pudo cargar la configuracion: %v", err.Error())
		panic("Abortando por error de configuracion")
	}
	ConfigurarLogger("kernel", globals.ClientConfig.LogLevel)
	Logger.Debug("Kernel iniciado")
	IniciarKernel()

	if err := http.ListenAndServe(":"+strconv.Itoa(globals.ClientConfig.PortKernel), nil); err != nil {
		Logger.Error(fmt.Sprintf("Error al iniciar servidor HTTP: %s", err.Error()))
		panic("Abortando por error al inicializar servidor")
	}

}

func IniciarConfiguracion(nombreConfig string) error {
	path := fmt.Sprintf("config/config-%s.json", nombreConfig)
	configFile, err := os.Open(path)
	if err != nil {
		return err
	}
	defer configFile.Close()

	jsonParser := json.NewDecoder(configFile)
	if err := jsonParser.Decode(globals.ClientConfig); err != nil {
		return err
	}
	return nil
}

func IniciarKernel() {
	InicializarLargoPlazo()
	InicializarCortoPlazo()
	go PlanificarMedianoPlazo()
}
