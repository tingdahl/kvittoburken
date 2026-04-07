INSERT INTO account_templates (account_number, name) VALUES 
(1910, 'Kassa'),
(1920, 'PlusGiro'),
(1930, 'Företagskonto/checkkonto/affärskonto'),
(1940, 'Övriga bankkonton'),
(2081, 'Aktiekapital'),
(2440, 'Leverantörsskulder'),
(3000, 'Försäljning inom Sverige'),
(4000, 'Inköp av varor från Sverige'),
(5010, 'Lokalhyra')
ON CONFLICT (account_number) DO NOTHING;
