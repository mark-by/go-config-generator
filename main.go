package main

import (
	"flag"
	"fmt"
	"go/format"
	"io/ioutil"
	"log"
	"reflect"
	"sort"
	"strings"
	"text/template"
	"time"

	"gopkg.in/yaml.v3"
)

type Generator struct {
	PackageName string
	Structs     []StructInfo
}

type StructInfo struct {
	Name   string
	Fields []FieldInfo
}

type FieldInfo struct {
	Name         string
	Type         string
	MapStructure string
	Comment      string
}

func main() {
	var (
		file   = flag.String("file", "", "Путь к файлу для записи")
		config = flag.String("config", "", "YAML файл конфигурации")
		pkg    = flag.String("package", "main", "Название пакета")
	)
	flag.Parse()

	if *file == "" || *config == "" {
		log.Fatal("Необходимо указать параметры -file и -config")
	}

	generator := &Generator{
		PackageName: *pkg,
	}

	// Читаем YAML файл
	data, err := ioutil.ReadFile(*config)
	if err != nil {
		log.Fatalf("Ошибка чтения файла %s: %v", *config, err)
	}

	// Парсим YAML
	var yamlData interface{}
	if err := yaml.Unmarshal(data, &yamlData); err != nil {
		log.Fatalf("Ошибка парсинга YAML: %v", err)
	}

	// Генерируем структуры
	if err := generator.generateFromYAML(yamlData); err != nil {
		log.Fatalf("Ошибка генерации: %v", err)
	}

	// Записываем в файл
	if err := generator.writeToFile(*file); err != nil {
		log.Fatalf("Ошибка записи в файл: %v", err)
	}

	fmt.Printf("Код успешно сгенерирован в файл: %s\n", *file)
}

func (g *Generator) generateFromYAML(data interface{}) error {
	// Создаем главную структуру Config
	mainStruct := StructInfo{
		Name:   "Config",
		Fields: []FieldInfo{},
	}

	yamlMap, ok := data.(map[string]interface{})
	if !ok {
		return fmt.Errorf("корневой элемент должен быть объектом")
	}

	// Сортируем ключи для стабильного порядка
	var keys []string
	for key := range yamlMap {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	// Обрабатываем каждую секцию
	for _, key := range keys {
		value := yamlMap[key]

		if subMap, ok := value.(map[string]interface{}); ok {
			// Это вложенная структура
			structName := toPascalCase(key) + "Config"

			// Добавляем поле в главную структуру
			mainStruct.Fields = append(mainStruct.Fields, FieldInfo{
				Name:         toPascalCase(key),
				Type:         structName,
				MapStructure: key,
			})

			// Создаем вложенную структуру
			subStruct := StructInfo{
				Name:   structName,
				Fields: []FieldInfo{},
			}

			// Сортируем поля вложенной структуры
			var subKeys []string
			for subKey := range subMap {
				subKeys = append(subKeys, subKey)
			}
			sort.Strings(subKeys)

			for _, subKey := range subKeys {
				subValue := subMap[subKey]
				fieldType := g.inferType(subValue)

				subStruct.Fields = append(subStruct.Fields, FieldInfo{
					Name:         toPascalCase(subKey),
					Type:         fieldType,
					MapStructure: subKey,
				})
			}

			g.Structs = append(g.Structs, subStruct)
		} else {
			// Это простое поле
			fieldType := g.inferType(value)
			mainStruct.Fields = append(mainStruct.Fields, FieldInfo{
				Name:         toPascalCase(key),
				Type:         fieldType,
				MapStructure: key,
			})
		}
	}

	// Добавляем главную структуру в начало
	g.Structs = append([]StructInfo{mainStruct}, g.Structs...)

	return nil
}

func (g *Generator) inferType(value interface{}) string {
	if value == nil {
		return "interface{}"
	}

	switch v := value.(type) {
	case string:
		// Проверяем, не является ли это duration
		if _, err := time.ParseDuration(v); err == nil && isDurationString(v) {
			return "time.Duration"
		}
		return "string"
	case int, int64:
		return "int"
	case float64:
		// В YAML числа без точки тоже могут быть float64
		if v == float64(int64(v)) {
			return "int"
		}
		return "float64"
	case bool:
		return "bool"
	case map[string]interface{}:
		return "map[string]interface{}"
	case []interface{}:
		if len(v) > 0 {
			elementType := g.inferType(v[0])
			return "[]" + elementType
		}
		return "[]interface{}"
	default:
		return fmt.Sprintf("interface{} // %s", reflect.TypeOf(value).String())
	}
}

func isDurationString(s string) bool {
	// Простая проверка на duration строки
	for _, suffix := range []string{"ns", "us", "µs", "ms", "s", "m", "h"} {
		if strings.HasSuffix(s, suffix) {
			return true
		}
	}
	return false
}

func toPascalCase(s string) string {
	parts := strings.Split(s, "_")
	for i, part := range parts {
		if len(part) > 0 {
			parts[i] = strings.ToUpper(part[:1]) + strings.ToLower(part[1:])
		}
	}
	return strings.Join(parts, "")
}

func (g *Generator) writeToFile(filename string) error {
	tmpl := `package {{.PackageName}}

{{if .HasTimeImport}}import "time"

{{end}}
{{range .Structs}}
{{if eq .Name "Config"}}// {{.Name}} общий конфиг приложения{{else}}// {{.Name}} содержит конфиги{{end}}
type {{.Name}} struct {
{{range .Fields}} {{.Name}} {{.Type}} ` + "`mapstructure:\"{{.MapStructure}}\"`" + `{{if .Comment}} // {{.Comment}}{{end}}
{{end}}}

{{end}}`

	t, err := template.New("config").Parse(tmpl)
	if err != nil {
		return fmt.Errorf("ошибка создания шаблона: %v", err)
	}

	// Проверяем, нужен ли импорт time
	hasTimeImport := false
	for _, structInfo := range g.Structs {
		for _, field := range structInfo.Fields {
			if field.Type == "time.Duration" {
				hasTimeImport = true
				break
			}
		}
		if hasTimeImport {
			break
		}
	}

	data := struct {
		*Generator
		HasTimeImport bool
	}{
		Generator:     g,
		HasTimeImport: hasTimeImport,
	}

	var buf strings.Builder
	if err := t.Execute(&buf, data); err != nil {
		return fmt.Errorf("ошибка выполнения шаблона: %v", err)
	}

	// Форматируем код
	formatted, err := format.Source([]byte(buf.String()))
	if err != nil {
		// Если форматирование не удалось, записываем неформатированный код
		formatted = []byte(buf.String())
		fmt.Printf("Предупреждение: не удалось отформатировать код: %v\n", err)
	}

	return ioutil.WriteFile(filename, formatted, 0644)
}
