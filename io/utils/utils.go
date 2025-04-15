package utils

import (
	"bytes"
	"io"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/sisoputnfrba/tp-golang/io/globals"
)

type Mensaje struct {
	Mensaje string `json:"mensaje"`
}


func IniciarConfiguracion(filePath string) *globals.Config {
	var config *globals.Config
	configFile, err := os.Open(filePath)
	if err != nil {
		log.Fatal(err.Error())
	}
	defer configFile.Close()

	jsonParser := json.NewDecoder(configFile)
	jsonParser.Decode(&config)

	return config
}


func ConfigurarLogger() {
	logFile, err := os.OpenFile("logsIO.log", os.O_CREATE|os.O_APPEND|os.O_RDWR, 0666)
	if err != nil {
		panic(err)
	}
	mw := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(mw)
}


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
	
	log.Println("Se ha establecido una conexion con IO")
	log.Printf("%+v\n", mensaje)

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok"))
}

func EnviarMensaje(ip string, puerto int, mensajeTxt string) {
	mensaje := Mensaje{Mensaje: mensajeTxt}
	body, err := json.Marshal(mensaje)
	if err != nil {
		log.Printf("error codificando mensaje: %s", err.Error())
	}
	
	url := fmt.Sprintf("http://%s:%d/mensaje", ip, puerto)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		log.Printf("error enviando mensaje a ip:%s puerto:%d -> %s", ip, puerto, err.Error())
		return
	}
	defer resp.Body.Close()
	log.Printf("respuesta del servidor: %s", resp.Status)
}

//CONEXIÓN CON KERNEL

func InicializarConexion(){
    if globals.ClientConfig == nil {
        log.Fatal("No se puede establecer conexión, configuración no inicializada.")
    }
    EnviarMensaje(globals.ClientConfig.IPKernel, globals.ClientConfig.PortKernel, "Soy el Modulo de IO")
}