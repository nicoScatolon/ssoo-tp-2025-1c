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

	"github.com/sisoputnfrba/tp-golang/kernel/dispositivos"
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
type PCB struct {
	Pid     int                `json:"pid"`
	Pc      int                `json:"pcb"`
	Mtiempo [TOTAL_ESTADOS]int `json:"mt"`
	Mestado [TOTAL_ESTADOS]int `json:"me"`
}
type HandshakeMemoria struct {
	PID     int `json:"pid"`
	Tamanio int `json:"tamanio"`
}
type HandshakeIo struct {
	Nombre string `json:"nombre"`
	IP     string `json:"ip"`
	Puerto int    `json:"puerto"`
}

//	type ProcesoIo struct {
//		PID     int `json:"pid"`
//		Duracion int `json:"duracion"`
//	}
type AvisoFinIO struct {
	Nombre string `json:"nombre"` // nombre del IO
}
type Cola[T any] struct {
	elementos []T
}

// ---------------CONFIGURACIONES---------------
func ConfigurarLogger() {
	logFile, err := os.OpenFile("logsKernel.log", os.O_CREATE|os.O_APPEND|os.O_RDWR, 0666)
	if err != nil {
		panic(err)
	}
	mw := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(mw)
}

//---------------FUNCIONES---------------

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
		fmt.Println("Tamaño Invalido", err)
		os.Exit(1)
	}
	//Creamos e inicializamos el primer proceso
	primerproceso := PCB{
		Pid:     0,
		Pc:      0,
		Mtiempo: make([]int, TOTAL_ESTADOS),
		Mestado: make([]int, TOTAL_ESTADOS),
	}
	// Aca tenemos que conectar con memoria para indicarle el tamaño, en caso afirmativo lo planificamos, en caso denegado exit¿?

}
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
func RealizarHandshakeMemoria(pid int, tamanio_proceso int) {
	handshake := HandshakeMemoria{
		PID:     pid,
		Tamanio: tamanio_proceso,
	}

	log.Println("Enviando handshake a Memoria...")
	if err := EnviarHandshakeMemoria(globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory, handshake); err != nil {
		log.Fatalf("Error enviando handshake: %s", err)
	}
}

func (cola *Cola[T]) EstaVacia() bool {
	return len(cola.elementos) == 0
}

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

	dispositivos.RegistrarModulo(handshake.Nombre, handshake.IP, handshake.Puerto)
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Handshake OK"))
}

func EnviarPedidoIO(nombre string, pid int, duracion int) {
	io := dispositivos.Obtener(nombre)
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
	dispositivos.Liberar(aviso.Nombre)

	// Desencolar y reenviar al siguiente
	siguienteProceso := dispositivos.ObtenerSiguienteBloqueado(aviso.Nombre)
	if siguienteProceso != nil {
		fmt.Printf("Reenviando proceso %d al IO %s.\n", siguienteProceso.PID, aviso.Nombre)
		dispositivos.Ocupar(aviso.Nombre)
		// Podrías almacenar duración por PID, aquí es hardcoded por simplicidad:
		EnviarAlModuloIO(aviso.Nombre, siguienteProceso.PID, siguienteProceso.Duracion)
	}
}

func EnviarMensajeMemoria() {

	if globals.ClientConfig == nil {
		log.Fatal("No se puede establecer conexión, configuración no inicializada.")

	}
	log.Printf("Kernel escuchando en puerto: %d", globals.ClientConfig.PortKernel)
	log.Printf("Enviando Mensaje a Memoria...")

	connectionUtils.EnviarMensaje(globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory, "Soy el Modulo de Kernel")
}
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
