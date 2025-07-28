package main

import (
	"log"
	"net/http"
	"os"
	"strconv"

	"github.com/sisoputnfrba/tp-golang/cpu/globals"
	"github.com/sisoputnfrba/tp-golang/cpu/utils"
)

func main() {
	// Verificar que se haya pasado el identificador como argumento obligatorio
	if len(os.Args) < 2 {
		log.Fatalln("Debe indicar un Identificador CPU.")
	}
	identificadorCPU := os.Args[1]

	var puertoStr string
	var puerto int
	var err error

	// Verificar si se paso el segundo argumento (puerto) o usar valor por defecto
	if len(os.Args) > 2 {
		puertoStr = os.Args[2]
	}

	utils.IniciarConfiguracionCPU(identificadorCPU)

	if puertoStr != "" {
		puerto, err = strconv.Atoi(puertoStr)
		if err != nil {
			log.Fatalf("El puerto debe ser un numero entero valido. Valor recibido: %s", puertoStr)
		}
		if puerto < 1024 || puerto > 65535 {
			log.Fatalf("Puerto fuera de rango permitido (1024 - 65535). Valor recibido: %d", puerto)
		}
		globals.ConfigCPU.PuertoCPU = puerto
	} else {
		log.Println("Advertencia: No se envio segundo parametro, se usara el puerto por defecto.")
		puerto = globals.ConfigCPU.PuertoCPU
	}

	log.Println("CPU iniciado")

	mux := http.NewServeMux()

	mux.HandleFunc("/dispatch", utils.HandleDispatch)
	mux.HandleFunc("/continuar", utils.HandleContinuar)
	mux.HandleFunc("/check-interrupt", utils.HandleInterrupt)

	utils.RealizarHandshake(identificadorCPU)

	utils.LevantarServidorHTTP(puerto, mux)
}
