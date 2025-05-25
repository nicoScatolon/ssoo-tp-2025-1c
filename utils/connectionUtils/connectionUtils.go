package connectionUtils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
)

type Handshake struct {
	Identificador string `json:"identificador"`
	IP            string `json:"ip"`
	Puerto        int    `json:"puerto"`
}

// Estructura simple para encapsular un mensaje de texto en formato JSON.
type Mensaje struct {
	Mensaje string `json:"mensaje"`
}

//Eliminé el ConfigurarLogger, cada módulo hará el suyo.

// IniciarConfiguracion abre y decodifica un archivo JSON de configuración
func IniciarConfiguracion(filePath string, config interface{}) error {
	configFile, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer configFile.Close()

	jsonParser := json.NewDecoder(configFile)
	if err := jsonParser.Decode(config); err != nil {
		return err
	}
	return nil
}

// ConfigurarLogger configura el logger para el módulo CPU
func ConfigurarLogger(nombreArchivo string) {
	logFile, err := os.OpenFile(nombreArchivo, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0666)
	if err != nil {
		log.Fatalf("Error al configurar el logger: %v", err)
	}

	multiWriter := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(multiWriter)
	log.Println("Logger configurado correctamente")
}

func LevantarServidorHTTP(nombreModulo string, puerto int, mux *http.ServeMux) {
	go func() {
		log.Printf("%s escuchando en el puerto %d\n", nombreModulo, puerto)
		if err := http.ListenAndServe(":"+strconv.Itoa(puerto), mux); err != nil {
			log.Fatalf("Error al iniciar servidor HTTP: %s", err.Error())
		}
	}()
}

// RecibirMensaje es un handler HTTP para recibir mensajes JSON.
// Decodifica el mensaje y lo imprime en logs. Devuelve estado HTTP 200 si es exitoso,
// y 400 si ocurre un error de decodificación.
func RecibirMensaje(w http.ResponseWriter, r *http.Request) {
	decoder := json.NewDecoder(r.Body)
	var mensaje Mensaje
	err := decoder.Decode(&mensaje)
	if err != nil {
		log.Printf("Error al decodificar mensaje: %s\n", err.Error())
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte("Error al decodificar mensaje"))
		return
	}

	log.Printf("Se ha establecido una conexion con: %s\n", r.RemoteAddr)
	log.Printf("%+v\n", mensaje)

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok"))
}

// EnviarMensaje envía un mensaje JSON a una IP y puerto específicos usando HTTP POST.
// Registra en logs si el envío fue exitoso o si ocurrió un error.
// Agregado: Manejar errores en la función EnviarMensaje
func EnviarMensaje(ip string, puerto int, mensajeTxt string) error {
	mensaje := Mensaje{Mensaje: mensajeTxt}
	body, err := json.Marshal(mensaje)
	if err != nil {
		log.Printf("error codificando mensaje: %s", err.Error())
		return err
	}

	url := fmt.Sprintf("http://%s:%d/mensaje", ip, puerto)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		log.Printf("error enviando mensaje a ip:%s puerto:%d -> %s", ip, puerto, err.Error())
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

func RecibirHandshake(w http.ResponseWriter, r *http.Request) {
	var handshake Handshake
	err := json.NewDecoder(r.Body).Decode(&handshake)
	if err != nil {
		log.Printf("Error al decodificar handshake: %s", err.Error())
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte("Error al decodificar handshake"))
		return
	}

	log.Printf("Handshake recibido:\nNombre: %s\nIP: %s\nPuerto: %d\n", handshake.Identificador, handshake.IP, handshake.Puerto)

	// Acá se podría guardar el módulo en una lista de conexiones activas, etc.

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Handshake OK"))
}
