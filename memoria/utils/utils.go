package utils

import (
	//"bytes"
	"encoding/json"
	"io"
	"log"
    "bufio"
    // "fmt"
	"time"
	"net/http"
	"os"
	"strconv"
	"github.com/sisoputnfrba/tp-golang/memoria/globals" 
	"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"

)

const TOTAL_ESTADOS = 8 //se harcodea el valor (viene asi desde kernel)


//============ Estructuras ===========================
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



//===========Memoria Sistema=========================

func LeerInstruccionesProceso(w http.ResponseWriter, r *http.Request) {
	var infoProceso Proceso

	if err := json.NewDecoder(r.Body).Decode(&infoProceso); err != nil {
		log.Printf("Error al decodificar handshake: %s", err)
		http.Error(w, "Error al decodificar JSON", http.StatusBadRequest)
		return
	}

	// Abrir el archivo recibido
	file, err := os.Open(infoProceso.Path)
	if err != nil {
		log.Printf("Error al abrir archivo %s: %v", infoProceso.Path, err)
		http.Error(w, "No se pudo abrir el archivo", http.StatusInternalServerError)
		return
	}
	defer file.Close()

	// Leer línea por línea
	var instrucciones []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		instrucciones = append(instrucciones, scanner.Text())
	}

	if err := scanner.Err(); err != nil {
		log.Printf("Error al leer archivo %s: %v", infoProceso.Path, err)
		http.Error(w, "Error al leer el archivo", http.StatusInternalServerError)
		return
	}

	// Guardar instrucciones en la matriz global
	globals.InstruccionesProcesos[infoProceso.Pcb.Pid] = instrucciones

    log.Printf("Archivo cargado: PID %d, %d instrucciones", infoProceso.Pcb.Pid, len(instrucciones))

	w.WriteHeader(http.StatusOK)
}

func RecibirSolicitudDeIntruccionDeCPU(w http.ResponseWriter, r *http.Request){
	var peticion struct {
		Pid            int `json:"pid"`
		NroInstruccion int `json:"nroInstruccion"`
	}

	// Decodificar el JSON recibido
	if err := json.NewDecoder(r.Body).Decode(&peticion); err != nil {
		// Si el JSON no es válido o falta algún campo, responde con error(400)
		http.Error(w, "Formato inválido", http.StatusBadRequest)
		return
	}

	instrucciones, ok := globals.InstruccionesProcesos[peticion.Pid]
	if !ok {
		// Si el PID no existe en la matriz, responde con error(404)
		http.Error(w, "PID no encontrado", http.StatusNotFound)
		return
	}

	if peticion.NroInstruccion < 0 || peticion.NroInstruccion >= len(instrucciones) {
		// Si el número de instrucción está fuera de rango, responde con error(400)
		http.Error(w, "Número de instrucción fuera de rango", http.StatusBadRequest)
		return
	}

	// Si todo está bien, devuelve la instrucción solicitada
	instruccion := instrucciones[peticion.NroInstruccion]

	// Responde con la instrucción en formato JSON
	resp := map[string]string{"instruccion": instruccion}
	json.NewEncoder(w).Encode(resp)

	log.Printf("PID %d solicitó instrucción %d: %s", peticion.Pid, peticion.NroInstruccion, instruccion)
}

func ObtenerEspacioLibre(w http.ResponseWriter, r *http.Request) {
	espacioLibre := 2048 // valor fijo mock
	// implementar la lógica para calcular el espacio libre real
	resp := map[string]int{"espacioLibre": espacioLibre}
	json.NewEncoder(w).Encode(resp)
}

//========== Otros ===================================

func ConfigurarLogger() {
	logFile, err := os.OpenFile("logsMemoria.log", os.O_CREATE|os.O_APPEND|os.O_RDWR, 0666)
	if err != nil {
		panic(err)
	}
	mw := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(mw)
}

func IniciarServidor(){

	globals.ClientConfig = &globals.Config{}
	err := connectionUtils.IniciarConfiguracion("config/configMemoria.json", globals.ClientConfig)

	if err != nil {
		log.Fatalf("No se pudo cargar la configuración: %s", err.Error())
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/mensaje", connectionUtils.RecibirMensaje)
	log.Printf("Memoria iniciado ")
	err = http.ListenAndServe(":"+strconv.Itoa(globals.ClientConfig.PortMemory), mux)

	if err != nil {
		log.Fatalf("Error al conectarse con el servidor")
	}
}







// func InicializarConexion(){
//     if globals.ClientConfig == nil {
//         log.Fatal("No se puede establecer conexión, configuración no inicializada.")
//     }
// 	connectionUtils.EnviarMensaje(globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory, "Soy el Modulo de Kernel")
// }
