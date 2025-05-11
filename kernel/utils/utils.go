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
	Path  string `json:"path"`
}
type PCB struct {
	Pid     int                `json:"pid"`
	Pc      int                `json:"pcb"`
	Mtiempo [TOTAL_ESTADOS]int `json:"mt"`
	Mestado [TOTAL_ESTADOS]int `json:"me"`
	TiempoEstado int64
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
	tamanioarchivo, err := strconv.Atoi(tamanioStr)
	if err != nil {
		log.Fatalf("Tamaño Invalido:%s", err)
		os.Exit(1)
	}
	//Creamos e inicializamos el primer proceso
	primerproceso := CrearProceso()

	if !RealizarHandshakeMemoria(primerproceso) {
		log.Fatal("Memoria no tiene suficientes recursos")
		os.Exit(1)
	}
	ColasEstados[ESTADO_NEW].Encolar(primerproceso)

}
// ---------------PROCESOS---------------
func InicializarLargoPlazo() {
	ConfigKernel := globals.ClientConfig()
	if ConfigKernel == nil{
		log.Fatalf("Error al inicializar configuracion")
	}
	switch ConfigKernel.ReadyIngressAlgorithm {
	case "FIFO":
		go InicializarFIFO()
	case "PMCP":
		go EjecutarPMCP()
	default:
		log.Printf("Algoritmo de planificación no válido: %s", ConfigKernel.ReadyIngressAlgorithm)
		}
} 

func InicializarFIFO(){ //Pregunto si esta vacia
	for{
	if !ColasEstados[ESTADO_NEW].EstaVacia(){
		ColasEstados[ESTADO_NEW].mutex.Lock()
		proceso := ColasEstados[ESTADO_NEW].ObtenerPrimero()
		ColasEsados[ESTADO_NEW].mutex.Unlock()
		//Si esta vacia entonces pregunto a memoria
		if RealizarHandshakeMemoria(*proceso) {
			// Habria que implementar calcularDuracion
			// Todavia no se me ocurre desde cuando podemos contabilizar en NEW
			duracion :=calcularDuracion(proceso.Pcb.TiempoEstado)
			ActualizarMetricas(&proceso.Pcb,ESTADO_NEW,duracion)
			
			ColasEstados[ESTADO_READY].mutex.Lock()
			ColasEstados[ESTADO_READY].Encolar(proceso)	
			ColasEstados[ESTADO_READY].mutex.Unlock()		
		}else 
		{	log.Pritnln("No hay memoria disponible, esperando la finalizacion de un proceso")
			<-notificarProceso  //Esto es un canal
			//Tiene que volver a esperar, supongo que vamos a tener que 
			// Hacer una espera bloqueante, que verifique si finalizo un proceso
			// En caso de que finalizo tiene que volver a hacer todo lo de arriba
		}
	}
	}
}
func CrearProceso (path string,tamanio int) *Proceso{
	proceso := Proceso{
		PCB : CrearPCB(),
		Tamanio : tamanio,
		Path : path,
	}
	ColasEstados[ESTADO_NEW].mutex.Lock()
	ColasEstados[ESTADO_NEW].Encolar(proceso)
	ColasEstados[ESTADO_NEW].mutex.Unlock()
return proceso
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
	cola.procesos = cola.procesos[1:]
	return primero
}

// Funcion de verificar si la cola esta vacia con mutex incluido
func (cola *ColaProcesos) EstaVacia() bool {
	cola.mutex.Lock()
	defer cola.mutex.Unlock()
	return len(cola.procesos) == 0
}

// ---------------MEMORIA---------------
func EnviarHandshakeMemoria(ip string, puerto int, handshake Proceso) error {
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
func RealizarHandshakeMemoria(pcb PCB, tamanio int ) bool {

	log.Println("Enviando handshake a Memoria...")
	if err := EnviarHandshakeMemoria(globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory, proceso); err != nil {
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
		log.Printf("Error al decodificar handshake: %s", err.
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


// ---------------INIT_PROC---------------
func INIT_PROC(archivo_pseudocodigo string, tamanio int) {
	nuevoProceso := Proceso{
		Pcb:     CrearPCB(),
		Tamanio: tamanio,
		Path:  archivo_pseudocodigo,
	}
	log.Printf("## (<PID:%d>) - Solicito syscall: <INIT_PROC>", nuevoProceso.Pcb.Pid)
	InicializarProceso(nuevoProceso)

}
func InicializarProceso(proceso Proceso) bool {
	go func ()  {
		if !ColasEstados[ESTADO_NEW].EstaVacia(){
			log.Printf("")
		}
	}
	return true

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
