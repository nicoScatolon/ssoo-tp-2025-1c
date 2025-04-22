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
	"time"

	"github.com/sisoputnfrba/tp-golang/io/globals"
	"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)
type Handshake struct {
	Nombre string `json:"nombre"`
	IP     string `json:"ip"`
	Puerto int    `json:"puerto"`
}

type SolicitudIO struct {
	PID    int `json:"pid"`
	Tiempo int `json:"tiempo"`
}

func ConfigurarLogger() {
	logFile, err := os.OpenFile("logsIO.log", os.O_CREATE|os.O_APPEND|os.O_RDWR, 0666)
	if err != nil {
		panic(err)
	}
	mw := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(mw)
}

func Log(level string, msg string) {
    if globals.ClientConfig.LogLevel == "DEBUG" || level == "INFO" {
        log.Println(msg)
    }
}

// Inicializar configuración de IO
func InicializarIO(configPath string) {
	ConfigurarLogger()
	globals.ClientConfig = &globals.Config{}
	err := connectionUtils.IniciarConfiguracion(configPath, globals.ClientConfig)
	if err != nil {
		log.Fatalf("No se pudo cargar la configuración: %s", err.Error())
	}
}

func LevantarServidorHTTP(puerto int, mux *http.ServeMux) {
	go func() {
		if err := http.ListenAndServe(":"+strconv.Itoa(puerto), mux); err != nil {
			log.Fatalf("Error al iniciar servidor HTTP: %s", err.Error())
		}
	}()
}

func EnviarHandshake(ip string, puerto int, handshake Handshake) error {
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

// Realizar Handshake con el Kernel
func RealizarHandshake(nombre string) {
	handshake := Handshake{
		Nombre: nombre,
		IP:     globals.ClientConfig.IPIO,
		Puerto: globals.ClientConfig.PortIO,
	}

	log.Println("Enviando handshake al Kernel...")
	if err := EnviarHandshake(globals.ClientConfig.IPKernel, globals.ClientConfig.PortKernel, handshake); err != nil {
		log.Fatalf("Error enviando handshake: %s", err)
	}
}

func NotificarFinIO(ip string, puerto int, pid int) error {
	mensaje := fmt.Sprintf("IO finalizó para PID %d", pid)
	return connectionUtils.EnviarMensaje(ip, puerto, mensaje)
}

func RecibirMensaje(w http.ResponseWriter, r *http.Request) {
	var solicitud SolicitudIO

	// Intentamos decodificar el JSON recibido en el cuerpo de la solicitud HTTP
	if err := json.NewDecoder(r.Body).Decode(&solicitud); err != nil {
		// En caso de error, respondemos con 400 Bad Request
		http.Error(w, "Error al decodificar la solicitud", http.StatusBadRequest)
		log.Printf("Error al decodificar JSON: %s", err)
		return
	}

	// Log de inicio de I/O
	Log("INFO", fmt.Sprintf("## PID: %d - Inicio de IO - Tiempo: %d ms", solicitud.PID, solicitud.Tiempo))

	// Simulación del tiempo de I/O
	time.Sleep(time.Duration(solicitud.Tiempo) * time.Millisecond)

	// Log de fin de I/O
	Log("INFO", fmt.Sprintf("## PID: %d - Fin de IO", solicitud.PID))

	// Notificación explícita al Kernel
	if err := NotificarFinIO(globals.ClientConfig.IPKernel, globals.ClientConfig.PortKernel, solicitud.PID); err != nil {
		log.Printf("Error notificando fin de IO al Kernel: %s", err)
	}
	

	// Respuesta de éxito
	respuesta := map[string]string{"status": "OK", "message": "Operación I/O completada"}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(respuesta)
}
