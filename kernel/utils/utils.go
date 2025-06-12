package utils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"
	"sync"
	"time"

	//"github.com/sisoputnfrba/tp-golang/kernel/dispositivos"
	//"github.com/sisoputnfrba/tp-golang/kernel/dispositivos"
	"github.com/sisoputnfrba/tp-golang/kernel/globals"
	connectionUtils "github.com/sisoputnfrba/tp-golang/utils/conexiones"
)

// ---------------CONSTANTES---------------
const (
	ESTADO_SIN_INICIALIZAR = iota
	ESTADO_NEW
	ESTADO_READY
	ESTADO_EXECUTE
	ESTADO_BLOCKED
	ESTADO_SUSP_READY
	ESTADO_SUSP_BLOCKED
	ESTADO_EXIT
)
const TOTAL_ESTADOS = 8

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
}
type HandshakeMemoria struct {
	PID     int    `json:"pid"`
	Tamanio int    `json:"tamanio"`
	Archivo string `json:"archivo"`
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
	ColaBloqueados []ProcesoIo // Lista de Procesos bloqueados esperando este IO
}
type ProcesoIo struct {
	PID      int `json:"pid"`
	Duracion int `json:"duracion"`
}

// Hay que usar un mutex ya que si el planificacdor de largo plazo y el de corto plazo estan intentando acceder al mismo estado
// puede haber problemas de sincronizacion
type ColaProcesos struct {
	mutex    sync.Mutex
	procesos []*Proceso
}

type ContextoEjecucion struct {
	PID int `json:"pid"`
	PC  int `json:"pc"`
}

type CPU struct {
	ID        string
	IP        string
	Puerto    int
	Ocupada   bool
	PIDActual int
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
    cpuLibreChan = make(chan struct{}, 1)  // Canal para avisar que hay CPU libre
    readyChan    = make(chan struct{}, 1)  // Canal para avisar que hay proceso READY
)


var memoriaDisponible = make(chan struct{}, 1) //Usamos un canal con buffer 1 para no bloquear al emisor si ya hay un aviso pendiente

var nuevoProcesoEnNew = make(chan struct{}, 1) 

// ---------------CONFIGURACIONES---------------
func ConfigurarLogger() {
	logFile, err := os.OpenFile("logsKernel.log", os.O_CREATE|os.O_APPEND|os.O_RDWR, 0666)
	if err != nil {
		panic(err)
	}
	mw := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(mw)
}

//---------------PROCESOINICIAL---------------

func ProcesoInicial() { // No esta terminada
	// Hay que ingresar el archivo_pseudocodigo y el tamaño del proceso
	if len(os.Args) < 3 { // El enter cuenta como otro dato asi que tiene que ser menor a  3
		fmt.Println("Ingrese el nombre del archivo y el tamaño del proceso")
		os.Exit(1)
	}

	archivo := os.Args[1]
	tamanioStr := os.Args[2]

	// El tamaño lo guardamos como string, entonces lo convertimos a entero
	tamanioarchivo, err := strconv.Atoi(tamanioStr)
	if err != nil {
		log.Fatalf("Tamaño Invalido:%s", err)
		os.Exit(1)
	}
	//Creamos e inicializamos el primer proceso
	primerproceso := CrearProceso(archivo, tamanioarchivo)

	if !RealizarHandshakeMemoria(primerproceso) {
		log.Fatal("Memoria no tiene suficientes recursos")
		os.Exit(1)
	}
	ColasEstados[ESTADO_NEW].Encolar(primerproceso)

}

// ---------------PROCESOS---------------
func InicializarLargoPlazo() {
	ConfigKernel := globals.ClientConfig
	if ConfigKernel == nil {
		log.Fatalf("Error al inicializar configuracion")
	}
	switch ConfigKernel.ReadyIngressAlgorithm {
	case "FIFO":
		go PlanificarLPConFIFO()
	case "PMCP":
		go PlanificarLPConPMCP()
	default:
		log.Printf("Algoritmo de planificación no válido: %s", ConfigKernel.ReadyIngressAlgorithm)
	}
}

func PlanificarLPConFIFO() {
	go func() {
		for {
			<-memoriaDisponible // Espera hasta que Memoria libere espacio

			log.Println("Memoria liberó espacio, buscando proceso en NEW...")

			proceso := ColasEstados[ESTADO_NEW].PrimeroCola()
			if RealizarHandshakeMemoria(proceso) {
				// Medir duración en NEW antes de sacarlo
				duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
				ActualizarMetricas(&proceso.Pcb, ESTADO_NEW, int(duracion.Milliseconds()))

				// Sacar de NEW y poner en READY
				ColasEstados[ESTADO_NEW].Desencolar()
				ColasEstados[ESTADO_READY].Encolar(proceso)
				log.Printf("## (<PID:%d>) Pasa del estado NEW al estado READY", proceso.Pcb.Pid)
				// Avisamos que hay proceso listo
    			select {
    			case readyChan <- struct{}{}:
    			default:
				}
			} else {
				log.Printf("Memoria sigue sin espacio para el proceso <%d>, se vuelve a esperar...", proceso.Pcb.Pid)
			}
		}
	}()
}

func PlanificarLPConPMCP() {
	go func() {
		for {
			select {
			case <-nuevoProcesoEnNew: //espera a que metan algo en NEW
				ColasEstados[ESTADO_READY].mutex.Lock()                                                //quizas hay que usar otro tipo de semaforo para que no llegue a encolar otro antes de hacer esto
				proceso := ColasEstados[ESTADO_NEW].procesos[len(ColasEstados[ESTADO_NEW].procesos)-1] //ultimo proceso encolado

				if RealizarHandshakeMemoria(proceso) {
					// Medir duración en NEW antes de sacarlo
					duracion := time.Since(proceso.Pcb.TiempoEntradaEstado)
					ActualizarMetricas(&proceso.Pcb, ESTADO_NEW, int(duracion.Milliseconds()))
					// Sacar de NEW y poner en READY
					ColasEstados[ESTADO_NEW].procesos = ColasEstados[ESTADO_NEW].procesos[:len(ColasEstados[ESTADO_NEW].procesos)-1]
					ColasEstados[ESTADO_READY].mutex.Unlock()

					ColasEstados[ESTADO_READY].Encolar(proceso)
					log.Printf("## (<PID:%d>) Pasa del estado NEW al estado READY", proceso.Pcb.Pid)
					    // Avisamos que hay proceso listo
    					select {
    					case readyChan <- struct{}{}:
    					default:
						}
					} else {
					ColasEstados[ESTADO_NEW].mutex.Unlock()
					log.Printf("Memoria no tiene espacio para el proceso <%d>. Queda en NEW.", proceso.Pcb.Pid)
				}
			case <-memoriaDisponible: // Espera hasta que Memoria libere espacio

				log.Println("Memoria liberó espacio, buscando proceso en NEW...")
				ColasEstados[ESTADO_NEW].mutex.Lock()
				procesoMenor := ColasEstados[ESTADO_NEW].ProcesoMenorTamanio()
				if RealizarHandshakeMemoria(procesoMenor) {
					duracion := time.Since(procesoMenor.Pcb.TiempoEntradaEstado)
					ActualizarMetricas(&procesoMenor.Pcb, ESTADO_NEW, int(duracion.Milliseconds()))
					proceso := ColasEstados[ESTADO_NEW].DesencolarMenorTamanio()
					ColasEstados[ESTADO_NEW].mutex.Unlock()
					ColasEstados[ESTADO_READY].Encolar(proceso)
					log.Printf("## (<PID:%d>) Pasa del estado NEW al estado READY", proceso.Pcb.Pid)
					    // Avisamos que hay proceso listo
    					select {
    					case readyChan <- struct{}{}:
    					default:
						}
				} else {
					ColasEstados[ESTADO_NEW].mutex.Unlock()
					log.Println("Memoria sigue sin espacio suficiente.")
				}
			}
		}
	}()
}

func CrearProceso(path string, tamanio int) *Proceso {
	proceso := &Proceso{
		Pcb:     CrearPCB(),
		Tamanio: tamanio,
		Path:    path,
	}
	return proceso
}

func InicializarCortoPlazo() {
	ConfigKernel := globals.ClientConfig
	if ConfigKernel == nil {
		log.Fatalf("Error al inicializar configuracion")
	}
	switch ConfigKernel.SchedulerAlgorithm {
	case "FIFO":
		go PlanificarCPConFIFO()
	case "SJF":
		go PlanificarCPConSJF()
	case "SRT":
		go PlanificarCPConSRT()
	default:
		log.Printf("Algoritmo de planificación no válido: %s", ConfigKernel.ReadyIngressAlgorithm)
	}
}

func PlanificarCPConFIFO() {
	go func ()  {
		for{
			<-readyChan
            <-cpuLibreChan
			for{
				primerProceso := ColasEstados[ESTADO_READY].PrimeroCola()
				if primerProceso != nil {
					if HayCPULibre(){
						cpu := ObtenerCPULibre()
						duracion := time.Since(primerProceso.Pcb.TiempoEntradaEstado)
						ActualizarMetricas(&primerProceso.Pcb, ESTADO_READY, int(duracion.Milliseconds()))
			
						proceso := ColasEstados[ESTADO_READY].Desencolar()
			
						EnviarADispatch(cpu, proceso.Pcb.Pid, proceso.Pcb.Pc)
						ColasEstados[ESTADO_EXECUTE].Encolar(proceso)
						log.Printf("## (<PID:%d>) Pasa del estado READY al estado EXECUTE", proceso.Pcb.Pid)
					}else{
						break
					}		
				}else{
					break
				}
			}
		}
	}()
}
		}
	}
}

// ---------------COLAS---------------
var ColasEstados = make(map[int]*ColaProcesos)

// Esto lo que hace es asociar a cada estado una cola, vamos a tener una cola por estado
func InitColas() {
	ColasEstados[ESTADO_SIN_INICIALIZAR] = &ColaProcesos{}
	ColasEstados[ESTADO_NEW] = &ColaProcesos{}
	ColasEstados[ESTADO_READY] = &ColaProcesos{}
	ColasEstados[ESTADO_BLOCKED] = &ColaProcesos{}
	ColasEstados[ESTADO_SUSP_READY] = &ColaProcesos{}
	ColasEstados[ESTADO_SUSP_BLOCKED] = &ColaProcesos{}
	ColasEstados[ESTADO_EXIT] = &ColaProcesos{}
}

// Funcion de encolar con mutex incluido
func (cola *ColaProcesos) Encolar(proceso *Proceso) {
	cola.mutex.Lock()
	defer cola.mutex.Unlock()
	proceso.Pcb.TiempoEntradaEstado = time.Now()
	cola.procesos = append(cola.procesos, proceso)
}

// Funcion de desencolar con mutex incluido
func (cola *ColaProcesos) Desencolar() *Proceso {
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

func (cola *ColaProcesos) DesencolarMenorTamanio() *Proceso {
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

// devuelve el primero de la cola con mutex incluido
func (cola *ColaProcesos) PrimeroCola() *Proceso {
	cola.mutex.Lock()
	defer cola.mutex.Unlock()
	if len(cola.procesos) == 0 {
		return nil
	}
	return cola.procesos[0]
}

// Funcion de verificar si la cola esta vacia con mutex incluido
func (cola *ColaProcesos) EstaVacia() bool {
	cola.mutex.Lock()
	defer cola.mutex.Unlock()
	return len(cola.procesos) == 0
}

// ---------------MEMORIA---------------
func EnviarHandshakeMemoria(ip string, puerto int, handshake *Proceso) error {
	body, err := json.Marshal(handshake)
	if err != nil {
		log.Printf("error codificando handshake: %s", err.Error())
		return err
	}

	url := fmt.Sprintf("http://%s:%d/handshake", ip, puerto)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		log.Printf("error enviando handshake a ip:%s puerto:%d -> %s", ip, puerto, err.Error())
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Printf("respuesta no exitosa del servidor: %s", resp.Status)
		return fmt.Errorf("respuesta no exitosa: %s", resp.Status)
	}

	log.Printf("respuesta del servidor: %s", resp.Status)
	return nil
}

func RealizarHandshakeMemoria(proceso *Proceso) bool {

	log.Println("Enviando handshake a Memoria...")
	if err := EnviarHandshakeMemoria(globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory, proceso); err != nil {
		log.Fatalf("Error enviando handshake: %s", err)
		return false
	}
	return true
}

func LiberacionMemoriaHandler(w http.ResponseWriter, r *http.Request) {
	log.Println("Señal de Memoria: espacio liberado")
	select {
	case memoriaDisponible <- struct{}{}:
	default:
	}
	w.WriteHeader(http.StatusOK)
}

// ---------------IO---------------
// esta en IO tiene cosas distintas habría que ver cual es mejor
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

	data := ProcesoIo{PID: pid, Duracion: duracion}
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
func RegistrarModulo(nombre, ip string, puerto int) {
	mutexIO.Lock()
	defer mutexIO.Unlock()

	modulosIO[nombre] = &DispositivoIO{
		Nombre:         nombre,
		IP:             ip,
		Puerto:         puerto,
		Ocupado:        false,
		ColaBloqueados: []ProcesoIo{},
	}

	fmt.Printf("Dispositivo IO registrado: %s (%s:%d)\n", nombre, ip, puerto)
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

// Syscall
func IO(nombreIO string, duracionMs int) {
	if !Existe(nombreIO) {
		fmt.Printf("IO %s no existe. Enviando proceso a EXIT.\n", nombreIO)
		//aca hay que mandar a exit el proceso
		return
	}

	io := Obtener(nombreIO)

	if io.Ocupado {
		fmt.Printf("IO %s ocupado. Bloqueando proceso.\n", nombreIO)
		//aca hay que bloquear el proceso
		//AgregarABloqueados(nombreIO, pid)
	} else {
		fmt.Printf("IO %s libre. Enviando proceso al módulo.\n", nombreIO)
		Ocupar(nombreIO)
		//aca hay que enviar el PID y la duracion a IO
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
func ObtenerSiguienteBloqueado(nombre string) *ProcesoIo {
	mutexIO.Lock()
	defer mutexIO.Unlock()
	if io, ok := modulosIO[nombre]; ok && len(io.ColaBloqueados) > 0 {
		proceso := io.ColaBloqueados[0]
		io.ColaBloqueados = io.ColaBloqueados[1:]
		return &proceso
	}
	return nil
}
func AgregarABloqueados(nombre string, proceso ProcesoIo) {
	mutexIO.Lock()
	defer mutexIO.Unlock()
	if io, ok := modulosIO[nombre]; ok {
		io.ColaBloqueados = append(io.ColaBloqueados, proceso)
	}
}

// ------------------CPU------------------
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

func RecibirDevolucionCPU(w http.ResponseWriter, r *http.Request) {
	var datos struct {
		PID    int    `json:"pid"`
		PC     int    `json:"pc"`
		Motivo string `json:"motivo"`
	}

	if err := json.NewDecoder(r.Body).Decode(&datos); err != nil {
		http.Error(w, "Error al decodificar", http.StatusBadRequest)
		return
	}

	fmt.Printf("CPU devolvió PID %d, PC %d, motivo: %s\n", datos.PID, datos.PC, datos.Motivo)

	// Liberar CPU (deberías tener un campo o identificarla por la conexión)
	// Replanificar si es necesario
	switch datos.Motivo {
	case "fin":
		FinalizarProceso(datos.PID)
	case "io":
		IrABlocked(datos.PID)
	case "desalojo":
		VolverAReady(datos.PID)
		PlanificarSiguiente() // Si corresponde
	}
}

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

func ObtenerCPULibre() *CPU {
	cpuMutex.Lock()
	defer cpuMutex.Unlock()
	for _, cpu := range cpusConectadas {
		if !cpu.Ocupada {
			cpu.Ocupada = true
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
	}
	 // Avisamos que hay CPU libre
	select {
	case cpuLibreChan <- struct{}{}:
	default:
	}
}

func EnviarADispatch(cpu *CPU, pid int, pc int) {
	body, _ := json.Marshal(map[string]int{
		"pid": pid,
		"pc":  pc,
	})
	url := fmt.Sprintf("http://%s:%d/dispatch", cpu.IP, cpu.Puerto)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		fmt.Printf("Error al enviar proceso a CPU %s: %s\n", cpu.ID, err)
		return
	}
	defer resp.Body.Close()
	fmt.Printf("Proceso %d enviado a CPU %s\n", pid, cpu.ID)
}

// ---------------INIT_PROC---------------
func INIT_PROC(archivo_pseudocodigo string, tamanio int) {
	nuevoProceso := CrearProceso(archivo_pseudocodigo, tamanio)
	log.Printf("## (<PID:%d>) - Solicito syscall: <INIT_PROC>", nuevoProceso.Pcb.Pid)
	log.Printf("## (<PID:%d>) Se crea el proceso - Estado: NEW", nuevoProceso.Pcb.Pid)
	if ColasEstados[ESTADO_NEW].EstaVacia() {
		for {
			// Preguntar para pasar a ready
			if RealizarHandshakeMemoria(nuevoProceso) {
				log.Printf("Proceso <%d> aceptado por Memoria", nuevoProceso.Pcb.Pid)

				ColasEstados[ESTADO_READY].Encolar(nuevoProceso)
				log.Printf("## (<PID:%d>) Pasa del estado NEW al estado READY", nuevoProceso.Pcb.Pid)
				// Avisamos que hay proceso listo
    			select {
				case readyChan <- struct{}{}:
    			default:
				}				
				break

			} else {
				log.Printf("Memoria no tiene espacio para el proceso <%d>. Esperando liberación...", nuevoProceso.Pcb.Pid)
				<-memoriaDisponible // Espera bloqueante
				log.Println("Señal recibida: Memoria liberó espacio.")
			}
		}
	} else {
		ColasEstados[ESTADO_NEW].mutex.Lock()
		ColasEstados[ESTADO_NEW].Encolar(nuevoProceso)
		select { // Avisar que hay un nuevo proceso en NEW para PMCP
		case nuevoProcesoEnNew <- struct{}{}:
		default:
		}
		ColasEstados[ESTADO_NEW].mutex.Unlock()
	}
}

func GenerarPID() int {
	pidMutex.Lock()
	defer pidMutex.Unlock()
	nextPID++
	return nextPID
}
func CrearPCB() PCB {
	return PCB{
		Pid:     GenerarPID(),
		Pc:      0,
		Mtiempo: [TOTAL_ESTADOS]int{},
		Mestado: [TOTAL_ESTADOS]int{},
	}
}

// ---------------EXIT---------------
// func EXIT() {
// 	log.Printf("Proceso PID %d invoco EXIT", ProcesoEnEjecuccion.pid)
// 	err := NotificarFinalizacionAMemoria(ProcesoEnEjecuccion.pid)
// 	if err != nill {
// 		log.Fatalf("Fallo al notificar finalizacion de Proceso PID %d a Memoria", ProcesoEnEjecuccion.pid)
// 		os.Exit(1)
// 	}
// 	LoguearMetricas(ProcesoEnEjecuccion)
// 	LiberarPCB(ProcesoEnEjecuccion)
// 	// La verdad que todavia no se como implementar esta funcion, vamos a tener que charlar como obtener el PID de cada CPU

// }

// ---------------METRICAS---------------
func ActualizarMetricas(pcbAActualizar *PCB, estado int, duracionMs int) {
	pcbAActualizar.Mtiempo[estado] += duracionMs
	pcbAActualizar.Mestado[estado]++
}

func LoguearMetricas(pcbALogear *PCB) {
	var nombresEstados = []string{

		"NEW", "READY", "EXECUTE", "BLOCKED", "SUSP_READY", "SUSP_BLOCKED", "EXIT",
	}
	log.Printf("## (<PID %d>) - Métricas de estado:", pcbALogear.Pid)
	for i, nombre := range nombresEstados {
		log.Printf("%s (%s_COUNT) %d (%s_TIME) %d ms",
			nombre,
			nombre,
			pcbALogear.Mestado[i],
			nombre,
			pcbALogear.Mtiempo[i],
		)
	}
}

// ---------------OTROS---------------
func IniciarServidor() {

	globals.ClientConfig = &globals.Config{}
	err := connectionUtils.IniciarConfiguracion("configKernel/config.json", globals.ClientConfig)

	if err != nil {
		log.Fatalf("No se pudo cargar la configuración: %s", err.Error())
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/mensaje", connectionUtils.RecibirMensaje)
	mux.HandleFunc("/memoria/liberada", LiberacionMemoriaHandler)
	mux.HandleFunc("/handshake_cpu", RecibirHandshakeCPU)
	mux.HandleFunc("/devolucion_cpu", RecibirDevolucionCPU)
	log.Printf("Kernel iniciado ")

	go func() {
		if err :=
			http.ListenAndServe(":"+strconv.Itoa(globals.ClientConfig.PortKernel), mux); err != nil { // Funcion bloqueante, espera indefinidamente hasta que reciba un mensaje
			log.Fatalf("Error al iniciar servidor HTTP: %s", err.Error())
		}
	}()
	//EnviarMensajeMemoria()
	//EnviarMensajeMemoria()
	// err = http.ListenAndServe(":"+strconv.Itoa(globals.ClientConfig.PortKernel), mux) // Funcion bloqueante, espera indefinidamente hasta que reciba un mensaje
	// log.Fatalf("Error al iniciar servidor HTTP: %s", err.Error())

	if err != nil {
		log.Fatalf("Error al conectarse con el servidor")
	}
	select {}
}
