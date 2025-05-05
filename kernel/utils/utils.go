package utils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"sync"

	//"github.com/sisoputnfrba/tp-golang/kernel/dispositivos"
	"github.com/sisoputnfrba/tp-golang/kernel/globals"
	connectionUtils "github.com/sisoputnfrba/tp-golang/utils/conexiones"
)

// ---------------CONSTANTES---------------
const (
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
	PCB     PCB
	Tamanio int
}
type PCB struct {
	Pid     int                `json:"pid"`
	Pc      int                `json:"pcb"`
	Mtiempo [TOTAL_ESTADOS]int `json:"mt"`
	Mestado [TOTAL_ESTADOS]int `json:"me"`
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
	procesos []*PCB
}

// ---------------VARIABLES---------------
var (
	modulosIO = make(map[string]*DispositivoIO)
	mutex     sync.Mutex
)
var (
	nextPID  = 1
	pidMutex sync.Mutex
)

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
	tamanio, err := strconv.Atoi(tamanioStr)
	if err != nil {
		log.Fatalf("Tamaño Invalido:%s", err)
		os.Exit(1)
	}
	//Creamos e inicializamos el primer proceso
	primerproceso := CrearPCB()

	if !RealizarHandshakeMemoria(primerproceso.Pid, tamanio, archivo) {
		log.Fatal("Memoria no tiene suficientes recursos")
		os.Exit(1)
	}
	log.Printf("Proceso inicial aceptado")

}

// ---------------MEMORIA---------------
func EnviarHandshakeMemoria(ip string, puerto int, handshake HandshakeMemoria) error {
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
func RealizarHandshakeMemoria(pid int, tamanio_proceso int, archivo_pseudocodigo string) bool {
	handshake := HandshakeMemoria{
		PID:     pid,
		Tamanio: tamanio_proceso,
		Archivo: archivo_pseudocodigo,
	}

	log.Println("Enviando handshake a Memoria...")
	if err := EnviarHandshakeMemoria(globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory, handshake); err != nil {
		log.Fatalf("Error enviando handshake: %s", err)
		return false
	}
	return true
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
		log.Printf("Error al decodificar handshake: %s", err.Error())
		http.Error(w, "Error al decodificar handshake", http.StatusBadRequest)
		return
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
	mutex.Lock()
	defer mutex.Unlock()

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
	mutex.Lock()
	defer mutex.Unlock()
	_, ok := modulosIO[nombre]
	return ok
}

// devuelve el puntero al DispositivoIO correspondiente
func Obtener(nombre string) *DispositivoIO {
	mutex.Lock()
	defer mutex.Unlock()
	return modulosIO[nombre]
}

// marca el IO como ocupado
func Ocupar(nombre string) {
	mutex.Lock()
	defer mutex.Unlock()
	if io, ok := modulosIO[nombre]; ok {
		io.Ocupado = true
	}
}

// marca el IO como libre
func Liberar(nombre string) {
	mutex.Lock()
	defer mutex.Unlock()
	if io, ok := modulosIO[nombre]; ok {
		io.Ocupado = false
	}
}
func IO(nombreIO string, duracionMs int) {
	if !Existe(nombreIO) {
		fmt.Printf("IO %s no existe. Enviando proceso %d a EXIT.\n", nombreIO, pid)
		//aca hay que mandar a exit el proceso
		return
	}

	io := Obtener(nombreIO)

	if io.Ocupado {
		fmt.Printf("IO %s ocupado. Bloqueando proceso %d.\n", nombreIO, pid)
		//aca hay que bloquear el proceso
		AgregarABloqueados(nombreIO, pid)
	} else {
		fmt.Printf("IO %s libre. Enviando proceso %d al módulo.\n", nombreIO, pid)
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
	mutex.Lock()
	defer mutex.Unlock()
	if io, ok := modulosIO[nombre]; ok && len(io.ColaBloqueados) > 0 {
		proceso := io.ColaBloqueados[0]
		io.ColaBloqueados = io.ColaBloqueados[1:]
		return &proceso
	}
	return nil
}
func AgregarABloqueados(nombre string, proceso ProcesoIo) {
	mutex.Lock()
	defer mutex.Unlock()
	if io, ok := modulosIO[nombre]; ok {
		io.ColaBloqueados = append(io.ColaBloqueados, proceso)
	}
}

// ---------------COLAS---------------
var ColasEstados = make(map[int]*ColaProcesos)

// Esto lo que hace es asociar a cada estado una cola, vamos a tener una cola por estado
func InitColas() {
	ColasEstados[ESTADO_NEW] = &ColaProcesos{}
	ColasEstados[ESTADO_READY] = &ColaProcesos{}
	ColasEstados[ESTADO_BLOCKED] = &ColaProcesos{}
	ColasEstados[ESTADO_SUSP_READY] = &ColaProcesos{}
	ColasEstados[ESTADO_SUSP_BLOCKED] = &ColaProcesos{}
	ColasEstados[ESTADO_EXIT] = &ColaProcesos{}
}

// Funcion de encolar con mutex incluido
func (cola *ColaProcesos) Encolar(pcb *PCB) {
	cola.mutex.Lock()
	defer cola.mutex.Unlock()
	cola.procesos = append(cola.procesos, pcb)
}

// Funcion de desencolar con mutex incluido
func (cola *ColaProcesos) Desencolar() *PCB {
	cola.mutex.Lock()
	defer cola.mutex.Unlock()
	if len(cola.procesos) == 0 {
		return nil
	}
	primero := cola.procesos[0]
	cola.procesos = cola.procesos[1:]
	return primero
}

// Funcion de verificar si la cola esta vacia con mutex incluido
func (cola *ColaProcesos) EstaVacia() bool {
	cola.mutex.Lock()
	defer cola.mutex.Unlock()
	return len(cola.procesos) == 0
}

// ---------------INIT_PROC---------------
func INIT_PROC(archivo_pseudocodigo string, tamanio int) {
	nuevoPCB := CrearPCB()
	if !RealizarHandshakeMemoria(nuevoPCB.Pid, tamanio, archivo_pseudocodigo) {
		log.Printf("Memoria no tiene recursos para el proceso %d", nuevoPCB.Pid)
		os.Exit(1)
	}
	ColasEstados[ESTADO_NEW].Encolar(nuevoPCB)
	log.Printf("## (<PID:%d>) - Se crea el proceso - Estado: NEW ", nuevoPCB.Pid) //Encolamos en la cola de estados NEW
}
func GenerarPID() int {
	pidMutex.Lock()
	defer pidMutex.Unlock()
	nextPID++
	return nextPID
}
func CrearPCB() *PCB {
	return &PCB{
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

//	func LoguearMetricas(pcbALogear *PCB) {
//		log.Printf("## (<PID %d>) -Metricas de estado: ", pcbALogear.Pid)
//		log.Printf("NEW (NEW_COUNT) %d (NEW_TIME) %d ms", pcbALogear.Mestado[ESTADO_NEW], pcbALogear.Mtiempo[ESTADO_NEW])
//		log.Printf("READY (READY_COUNT) %d (READY_TIME) %d ms", pcbALogear.Mestado[ESTADO_READY], pcbALogear.Mtiempo[ESTADO_READY])
//		log.Printf("EXECUTE (EXECUTE_COUNT) %d (EXECUTE_TIME) %d ms", pcbALogear.Mestado[ESTADO_EXECUTE], pcbALogear.Mtiempo[ESTADO_EXECUTE])
//		log.Printf("BLOCKED (BLOCKED_COUNT) %d (BLOCKED_TIME) %d ms", pcbALogear.Mestado[ESTADO_BLOCKED], pcbALogear.Mtiempo[ESTADO_BLOCKED])
//		log.Printf("SUSP_READY (SUSP_READY_COUNT) %d (SUSP_READY_TIME) %d ms", pcbALogear.Mestado[ESTADO_SUSP_READY], pcbALogear.Mtiempo[ESTADO_SUSP_READY])
//		log.Printf("SUSP_BLOCKED (SUSP_BLOCKED_COUNT) %d (SUSP_BLOCKED_TIME) %d ms", pcbALogear.Mestado[ESTADO_SUSP_BLOCKED], pcbALogear.Mtiempo[ESTADO_SUSP_BLOCKED])
//		log.Printf("EXIT (EXIT_COUNT) %d (EXIT_TIME) %d ms", pcbALogear.Mestado[ESTADO_EXIT], pcbALogear.Mtiempo[ESTADO_EXIT])
//	}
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
func CreacionProcesos() {
	// Empezar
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
	log.Printf("Kernel iniciado ")

	go func() {
		if err :=
			http.ListenAndServe(":"+strconv.Itoa(globals.ClientConfig.PortKernel), mux); err != nil { // Funcion bloqueante, espera indefinidamente hasta que reciba un mensaje
			log.Fatalf("Error al iniciar servidor HTTP: %s", err.Error())
		}
	}()
	//EnviarMensajeMemoria()
	// err = http.ListenAndServe(":"+strconv.Itoa(globals.ClientConfig.PortKernel), mux) // Funcion bloqueante, espera indefinidamente hasta que reciba un mensaje
	// log.Fatalf("Error al iniciar servidor HTTP: %s", err.Error())

	if err != nil {
		log.Fatalf("Error al conectarse con el servidor")
	}
	select {}
}
